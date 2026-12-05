package handoff

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newHTTPFixture(t *testing.T) (*httptest.Server, *Service) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "api-handoffs.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	service := NewService(store)
	service.SetClock(func() time.Time { return testNow })
	server := httptest.NewServer(NewHandler(service))
	t.Cleanup(server.Close)
	return server, service
}

func requestJSON(t *testing.T, method, target string, body string) (int, map[string]any) {
	t.Helper()
	request, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, target, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	var decoded map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatalf("decode response %q: %v", data, err)
		}
	}
	return response.StatusCode, decoded
}

func TestHandoffPageUsesAPIInterface(t *testing.T) {
	server, _ := newHTTPFixture(t)
	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("GET page: %v", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read page: %v", err)
	}
	page := string(data)
	for _, marker := range []string{"兼容性检查", "拒绝原因", "/api/v1/handoffs", "旧计划（原值）"} {
		if !strings.Contains(page, marker) {
			t.Errorf("handoff page missing %q", marker)
		}
	}
	if contentType := response.Header.Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("content type = %q", contentType)
	}
}

func TestMockSamplesExposeMultipleVersions(t *testing.T) {
	server, _ := newHTTPFixture(t)
	status, body := requestJSON(t, http.MethodGet, server.URL+"/api/v1/mock/samples", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %+v", status, body)
	}
	items, ok := body["items"].([]any)
	if !ok || len(items) < 5 {
		t.Fatalf("mock samples not returned: %+v", body)
	}
	versions := make(map[string]bool)
	for _, raw := range items {
		item := raw.(map[string]any)
		versions[item["tool_version"].(string)] = true
	}
	for _, version := range []string{ToolVersionCurrent, ToolVersionCompatible, ToolVersionDeprecated} {
		if !versions[version] {
			t.Errorf("mock samples missing version %s", version)
		}
	}
}

func TestMockRunAndHandoffAPI(t *testing.T) {
	server, service := newHTTPFixture(t)
	status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/mock/samples/active-v2/run", "{}")
	if status != http.StatusOK {
		t.Fatalf("mock run status = %d, body = %+v", status, body)
	}
	handoffValue, ok := body["handoff"].(map[string]any)
	if !ok {
		t.Fatalf("handoff missing from mock response: %+v", body)
	}
	taskID := handoffValue["task_id"].(string)
	if handoffValue["status"] != StatusAccepted {
		t.Fatalf("mock status = %v", handoffValue["status"])
	}
	if handoffValue["checkpoint_after"].(float64) != 2 {
		t.Fatalf("checkpoint_after = %v", handoffValue["checkpoint_after"])
	}

	status, body = requestJSON(t, http.MethodGet, server.URL+"/api/v1/handoffs?task_id="+taskID, "")
	if status != http.StatusOK {
		t.Fatalf("list status = %d, body = %+v", status, body)
	}
	list, ok := body["items"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("handoff list = %+v", body)
	}
	item := list[0].(map[string]any)
	if item["compatibility"] == nil || len(item["compatibility"].([]any)) == 0 {
		t.Fatalf("compatibility reasons not displayed: %+v", item)
	}

	cp, err := service.Checkpoint(taskID)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if cp.Version != 2 {
		t.Fatalf("checkpoint version = %d, want 2", cp.Version)
	}
}

func TestRetiredMockRunReturnsFallback(t *testing.T) {
	server, service := newHTTPFixture(t)
	status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/mock/samples/retired-v09/run", "{}")
	if status != http.StatusOK {
		t.Fatalf("mock run status = %d, body = %+v", status, body)
	}
	handoffValue := body["handoff"].(map[string]any)
	if handoffValue["status"] != StatusFallback {
		t.Fatalf("status = %v, want fallback", handoffValue["status"])
	}
	reasons := handoffValue["rejection_reasons"].([]any)
	found := false
	for _, raw := range reasons {
		if raw.(map[string]any)["code"] == "TOOL_VERSION_DEPRECATED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("deprecated reason missing: %+v", reasons)
	}
	taskID := handoffValue["task_id"].(string)
	cp, err := service.Checkpoint(taskID)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if cp.Version != 4 {
		t.Fatalf("rejected mock run moved checkpoint to %d", cp.Version)
	}
}

func TestSubmitRejectsMalformedJSON(t *testing.T) {
	server, _ := newHTTPFixture(t)
	status, body := requestJSON(t, http.MethodPost, server.URL+"/api/v1/handoffs", `{"task_id":`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %+v", status, body)
	}
	if message, ok := body["error"].(string); !ok || !strings.Contains(message, "invalid JSON") {
		t.Fatalf("error = %+v", body)
	}
}
