package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"contractobligations/internal/domain"
	"contractobligations/internal/engine"
	"contractobligations/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.CreateContract(domain.Contract{ID: "k1", Name: "c", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	return New(eng).Handler()
}

func do(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v body=%s", path, err, rec.Body.String())
		}
	}
	return rec.Code, out
}

func doRaw(t *testing.T, h http.Handler, method, path string) (int, []any) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(nil))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out []any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return rec.Code, out
}

func TestHTTPClauseLifecycleAndRecompute(t *testing.T) {
	h := newTestServer(t)

	var status int
	var body map[string]any

	if status, body = do(t, h, http.MethodPost, "/api/clauses", map[string]any{
		"id": "b", "contractId": "k1", "kind": "obligation",
		"text": "b", "priority": 1,
	}); status != http.StatusCreated {
		t.Fatalf("create b: %d %v", status, body)
	}
	if status, body = do(t, h, http.MethodPost, "/api/clauses", map[string]any{
		"id": "a", "contractId": "k1", "kind": "obligation",
		"text": "a", "priority": 1, "refIds": []string{"b"},
		"source": map[string]any{"origin": "test"},
	}); status != http.StatusCreated {
		t.Fatalf("create a: %d %v", status, body)
	}

	status, body = do(t, h, http.MethodGet, "/api/obligations/a", nil)
	if status != http.StatusOK {
		t.Fatalf("get obligation: %d %v", status, body)
	}
	if body["status"] != "active" {
		t.Fatalf("unexpected status %v", body["status"])
	}

	// Closing a cycle through the HTTP API triggers re-detection.
	status, body = do(t, h, http.MethodPut, "/api/clauses/b", map[string]any{
		"contractId": "k1", "kind": "obligation",
		"text": "b", "priority": 1, "refIds": []string{"a"},
	})
	if status != http.StatusOK {
		t.Fatalf("update b: %d %v", status, body)
	}
	recompute, _ := body["recompute"].(map[string]any)
	cycles, _ := recompute["cycles"].([]any)
	if len(cycles) != 1 {
		t.Fatalf("expected one cycle over HTTP, got %v", recompute)
	}

	code, rawCycles := doRaw(t, h, http.MethodGet, "/api/cycles")
	if code != http.StatusOK {
		t.Fatalf("cycles endpoint: %d", status)
	}
	if len(rawCycles) != 1 {
		t.Fatalf("expected one persisted cycle, got %v", rawCycles)
	}

	// Deleting a referenced clause is rejected with 409.
	status, body = do(t, h, http.MethodDelete, "/api/clauses/b", nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 for in-use deletion, got %d %v", status, body)
	}
}

func TestHTTPDanglingRefRejected(t *testing.T) {
	h := newTestServer(t)
	status, body := do(t, h, http.MethodPost, "/api/clauses", map[string]any{
		"id": "x", "contractId": "k1", "kind": "obligation",
		"text": "x", "refIds": []string{"missing"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %v", status, body)
	}
}

func TestHTTPSnapshotRollbackFlow(t *testing.T) {
	h := newTestServer(t)
	do(t, h, http.MethodPost, "/api/clauses", map[string]any{
		"id": "o1", "contractId": "k1", "kind": "obligation", "text": "v1",
	})
	status, body := do(t, h, http.MethodPost, "/api/snapshots", map[string]any{"label": "base"})
	if status != http.StatusCreated {
		t.Fatalf("snapshot: %d %v", status, body)
	}
	snapID, _ := body["id"].(string)

	do(t, h, http.MethodPut, "/api/clauses/o1", map[string]any{
		"contractId": "k1", "kind": "obligation", "text": "v2",
	})
	status, body = do(t, h, http.MethodPost, "/api/snapshots/"+snapID+"/rollback", nil)
	if status != http.StatusOK {
		t.Fatalf("rollback: %d %v", status, body)
	}
	status, body = do(t, h, http.MethodGet, "/api/obligations/o1", nil)
	if body["text"] != "v1" {
		t.Fatalf("rollback over HTTP failed: %v", body["text"])
	}
}

func TestHTTPMockExtractionAndInterpretation(t *testing.T) {
	h := newTestServer(t)
	do(t, h, http.MethodPost, "/api/clauses", map[string]any{
		"id": "o1", "contractId": "k1", "kind": "obligation",
		"text": "provide reasonable assistance promptly",
	})
	status, body := do(t, h, http.MethodGet, "/api/extract/o1", nil)
	if status != http.StatusOK || body["ambiguous"] != true {
		t.Fatalf("extraction failed: %d %v", status, body)
	}

	status, body = do(t, h, http.MethodPost, "/api/clauses/o1/interpretations", map[string]any{
		"author": "legal", "text": "reasonable means 5 days",
	})
	if status != http.StatusCreated {
		t.Fatalf("interpretation: %d %v", status, body)
	}
	status, body = do(t, h, http.MethodGet, "/api/obligations/o1", nil)
	if body["interpretation"] != "reasonable means 5 days" {
		t.Fatalf("interpretation not presented: %v", body)
	}
}
