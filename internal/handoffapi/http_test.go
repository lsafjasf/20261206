package handoffapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"handoffsvc/internal/handoff"
)

var errBoom = errors.New("inbox unavailable")

func setup(t *testing.T) (http.Handler, *handoff.MockTransport) {
	t.Helper()
	store, err := handoff.NewFileStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	transport := handoff.NewMockTransport()
	svc := handoff.NewService(store,
		handoff.WithTransport(transport),
		handoff.WithLeaseTTL(time.Minute),
	)
	svc.RegisterSideEffect("notify", func(_ context.Context, key string) (string, error) {
		return "notified:" + key, nil
	})
	return NewHandler(svc), transport
}

func do(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func TestHTTPFullHandoffLifecycle(t *testing.T) {
	h, _ := setup(t)

	status, taskBody := do(t, h, http.MethodPost, "/tasks", map[string]any{
		"id":    "t1",
		"title": "api task",
		"owner": map[string]string{"id": "agent-a", "session": "sess-a"},
		"drafts": []map[string]string{
			{"id": "d1", "title": "p", "content": "v1"},
		},
		"approvals": []map[string]string{
			{"id": "ap1", "kind": "deploy", "status": "pending"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d body=%v", status, taskBody)
	}

	// Old executor can write before handoff.
	status, _ = do(t, h, http.MethodPut, "/tasks/t1/drafts/d1", map[string]any{
		"actor":   map[string]string{"id": "agent-a", "session": "sess-a"},
		"title":   "p",
		"content": "v2",
	})
	if status != http.StatusOK {
		t.Fatalf("owner draft update status = %d", status)
	}

	status, pkgBody := do(t, h, http.MethodPost, "/tasks/t1/handoffs", map[string]any{
		"from":   map[string]string{"id": "agent-a", "session": "sess-a"},
		"to":     map[string]string{"id": "agent-b", "session": "sess-b"},
		"reason": "rotation",
	})
	if status != http.StatusCreated {
		t.Fatalf("initiate status = %d body=%v", status, pkgBody)
	}
	handoffID, _ := pkgBody["id"].(string)

	// Old executor write now maps to 403 stale_executor.
	status, errBody := do(t, h, http.MethodPut, "/tasks/t1/drafts/d1", map[string]any{
		"actor":   map[string]string{"id": "agent-a", "session": "sess-a"},
		"title":   "p",
		"content": "v3",
	})
	if status != http.StatusForbidden || errBody["code"] != handoff.CodeStaleExecutor {
		t.Fatalf("stale write status = %d body=%v", status, errBody)
	}

	// First accept succeeds; duplicate accept stays 200 and idempotent.
	status, _ = do(t, h, http.MethodPost, "/handoffs/"+handoffID+"/accept", map[string]any{
		"receiver": map[string]string{"id": "agent-b", "session": "sess-b"},
	})
	if status != http.StatusOK {
		t.Fatalf("first accept status = %d", status)
	}
	status, again := do(t, h, http.MethodPost, "/handoffs/"+handoffID+"/accept", map[string]any{
		"receiver": map[string]string{"id": "agent-b", "session": "sess-b"},
	})
	if status != http.StatusOK || again["status"] != "accepted" {
		t.Fatalf("duplicate accept status = %d body=%v", status, again)
	}

	// Wrong receiver maps to 403.
	status, wrong := do(t, h, http.MethodPost, "/handoffs/"+handoffID+"/accept", map[string]any{
		"receiver": map[string]string{"id": "agent-c", "session": "sess-c"},
	})
	if status != http.StatusForbidden || wrong["code"] != handoff.CodeWrongReceiver {
		t.Fatalf("wrong receiver status = %d body=%v", status, wrong)
	}

	// Trace includes receiver permissions and the event trail.
	status, trace := do(t, h, http.MethodGet,
		"/tasks/t1/trace?receiverId=agent-b&receiverSession=sess-b", nil)
	if status != http.StatusOK {
		t.Fatalf("trace status = %d", status)
	}
	events, _ := trace["events"].([]any)
	if len(events) < 4 {
		t.Fatalf("trace events too short: %v", trace["events"])
	}
}

func TestHTTPDeliveryFailureAndRetry(t *testing.T) {
	h, transport := setup(t)
	transport.FailNext(1, errBoom)

	do(t, h, http.MethodPost, "/tasks", map[string]any{
		"id":    "t2",
		"title": "retry task",
		"owner": map[string]string{"id": "agent-a", "session": "sess-a"},
	})
	status, pkgBody := do(t, h, http.MethodPost, "/tasks/t2/handoffs", map[string]any{
		"from": map[string]string{"id": "agent-a", "session": "sess-a"},
		"to":   map[string]string{"id": "agent-b", "session": "sess-b"},
	})
	if status != http.StatusCreated || pkgBody["status"] != "failed" {
		t.Fatalf("failed delivery status=%d body=%v", status, pkgBody)
	}
	handoffID, _ := pkgBody["id"].(string)

	status, retried := do(t, h, http.MethodPost, "/handoffs/"+handoffID+"/retry", map[string]any{
		"actor": map[string]string{"id": "agent-a", "session": "sess-a"},
	})
	if status != http.StatusOK || retried["status"] != "delivered" {
		t.Fatalf("retry status=%d body=%v", status, retried)
	}

	status, _ = do(t, h, http.MethodPost, "/handoffs/"+handoffID+"/accept", map[string]any{
		"receiver": map[string]string{"id": "agent-b", "session": "sess-b"},
	})
	if status != http.StatusOK {
		t.Fatalf("accept after retry status=%d", status)
	}
}
