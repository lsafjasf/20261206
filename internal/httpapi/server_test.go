package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"retrievalplan/internal/mock"
	"retrievalplan/internal/plan"
	"retrievalplan/internal/store"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	st := store.New(t.TempDir())
	if err := st.Init(); err != nil {
		t.Fatal(err)
	}
	provider := mock.New(100)
	service := plan.New(st, provider)
	handler := New(service, provider, log.New(io.Discard, "", 0))
	return httptest.NewServer(handler)
}

func requestJSON(t *testing.T, client *http.Client, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return response.StatusCode, payload
}

func TestHTTPPlanLifecycleAndGate(t *testing.T) {
	server := newTestServer(t)
	defer server.Close()
	client := server.Client()

	status, payload := requestJSON(t, client, http.MethodPost, server.URL+"/api/v1/plans", map[string]any{
		"id": "case-review", "name": "Case review", "created_by": "alice",
		"filters": []map[string]any{
			{"id": "tenant", "field": "tenant", "operator": "eq", "values": []string{"acme"}},
			{"id": "status", "field": "status", "operator": "eq", "values": []string{"open"}},
			{"id": "window", "field": "created_at", "operator": "between", "values": []string{"2025-01-01", "2025-12-31"}},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create status=%d payload=%v", status, payload)
	}

	status, payload = requestJSON(t, client, http.MethodPost, server.URL+"/api/v1/plans/case-review/versions/1/execute", nil)
	if status != http.StatusOK {
		t.Fatalf("execute without body should use defaults: status=%d payload=%v", status, payload)
	}

	status, payload = requestJSON(t, client, http.MethodPost, server.URL+"/api/v1/plans/case-review/versions/1/recall",
		map[string]any{"limit": 100})
	if status != http.StatusOK {
		t.Fatalf("recall status=%d payload=%v", status, payload)
	}
	if payload["cache_hit"] != false {
		t.Fatalf("expected a cache miss: %v", payload)
	}

	status, candidatePayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/candidates", map[string]any{
			"base_version": 1, "created_by": "alice", "goal": "expand coverage",
			"proposed_filters": []map[string]any{
				{"id": "status", "field": "status", "operator": "eq", "values": []string{"open"}},
				{"id": "recent", "field": "created_at", "operator": "gte", "values": []string{"2025-06-01"}},
			},
		})
	if status != http.StatusCreated {
		t.Fatalf("candidates status=%d payload=%v", status, candidatePayload)
	}
	candidates, ok := candidatePayload["candidates"].([]any)
	if !ok || len(candidates) != 2 {
		t.Fatalf("expected two candidates: %v", candidatePayload)
	}

	status, gatePayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/versions/2/recall", map[string]any{"limit": 100})
	if status != http.StatusConflict {
		t.Fatalf("expected 409 gate, got %d: %v", status, gatePayload)
	}
	errorBody, _ := gatePayload["error"].(map[string]any)
	if errorBody["code"] != "unconfirmed_broad_conditions" {
		t.Fatalf("unexpected gate payload: %v", gatePayload)
	}

	status, confirmPayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/versions/2/confirm",
		map[string]any{"actor": "alice", "note": "reviewed"})
	if status != http.StatusOK {
		t.Fatalf("confirm status=%d payload=%v", status, confirmPayload)
	}
	if confirmPayload["executable"] != true {
		t.Fatalf("version should be executable: %v", confirmPayload)
	}

	status, recallPayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/versions/2/recall", map[string]any{"limit": 100})
	if status != http.StatusOK {
		t.Fatalf("confirmed recall status=%d payload=%v", status, recallPayload)
	}
	if recallPayload["diff_scope"] == nil {
		t.Fatalf("expected diff scope: %v", recallPayload)
	}

	status, comparePayload := requestJSON(t, client, http.MethodGet,
		server.URL+"/api/v1/plans/case-review/compare?left=1&right=2", nil)
	if status != http.StatusOK {
		t.Fatalf("compare status=%d payload=%v", status, comparePayload)
	}
	if comparePayload["broadening"] != true {
		t.Fatalf("comparison should report broadening: %v", comparePayload)
	}

	status, selectPayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/versions/2/select", map[string]any{
			"actor": "alice", "rationale": "within review budget", "compared_versions": []int{1},
		})
	if status != http.StatusOK {
		t.Fatalf("select status=%d payload=%v", status, selectPayload)
	}
	selections, ok := selectPayload["selections"].([]any)
	if !ok || len(selections) != 1 {
		t.Fatalf("selection was not returned: %v", selectPayload)
	}

	status, rollbackPayload := requestJSON(t, client, http.MethodPost,
		server.URL+"/api/v1/plans/case-review/rollback", map[string]any{
			"target_version": 1, "actor": "alice", "rationale": "review failed",
		})
	if status != http.StatusCreated {
		t.Fatalf("rollback status=%d payload=%v", status, rollbackPayload)
	}
	if rollbackPayload["rollback_point"] == nil {
		t.Fatalf("rollback point missing: %v", rollbackPayload)
	}

	status, cachePayload := requestJSON(t, client, http.MethodGet,
		server.URL+"/api/v1/plans/case-review/versions/2/cache", nil)
	if status != http.StatusOK || cachePayload["count"].(float64) < 1 {
		t.Fatalf("cache listing status=%d payload=%v", status, cachePayload)
	}

	status, failuresPayload := requestJSON(t, client, http.MethodGet, server.URL+"/api/v1/failures", nil)
	if status != http.StatusOK {
		t.Fatalf("failures status=%d payload=%v", status, failuresPayload)
	}
}

func TestHTTPIndexAndErrors(t *testing.T) {
	server := newTestServer(t)
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "检索计划控制台") {
		t.Fatalf("index status=%d body=%s", response.StatusCode, body)
	}

	response, err = server.Client().Get(server.URL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown route status=%d", response.StatusCode)
	}

	status, payload := requestJSON(t, server.Client(), http.MethodGet,
		server.URL+"/api/v1/plans/case-review/versions/not-a-number", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid version status=%d payload=%v", status, payload)
	}
}
