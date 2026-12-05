package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"csvimport/internal/session"
)

func newTestServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	base := t.TempDir()
	mockDir := filepath.Join(base, "mock")
	if err := os.MkdirAll(mockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// GBK encoded "a,b\n1,\xc4\xe3\n" (value is 你).
	fixture := append([]byte("a,b\n1,"), 0xc4, 0xe3, 0x0a)
	if err := os.WriteFile(filepath.Join(mockDir, "f.csv"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	manager, err := session.NewManager(filepath.Join(base, "archive"), mockDir)
	if err != nil {
		t.Fatal(err)
	}
	return New(manager), base
}

func do(t *testing.T, h http.Handler, method, path string, body any) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code >= 400 {
		t.Fatalf("%s %s -> %d: %s", method, path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestApprovalWorkflowOverHTTP(t *testing.T) {
	h, _ := newTestServer(t)

	created := do(t, h, http.MethodPost, "/api/sessions", map[string]string{"file": "f.csv"})
	id := created["id"].(string)
	if created["status"] != "draft" {
		t.Fatalf("status = %v", created["status"])
	}

	// Switch to the wrong encoding, then back; each switch is a checkpoint.
	do(t, h, http.MethodPost, "/api/sessions/"+id+"/reparse",
		map[string]string{"encoding": "utf-8", "delimiter": ",", "note": "wrong"})
	do(t, h, http.MethodPost, "/api/sessions/"+id+"/reparse",
		map[string]string{"encoding": "gbk", "delimiter": ",", "note": "corrected"})

	mapped := do(t, h, http.MethodPut, "/api/sessions/"+id+"/columns/1",
		map[string]string{"mappedField": "name"})
	cols := mapped["columns"].([]any)
	col1 := cols[1].(map[string]any)
	if col1["processStatus"] != "mapped" || col1["state"] != "stale" {
		t.Fatalf("column 1 = %+v", col1)
	}

	do(t, h, http.MethodPost, "/api/sessions/"+id+"/columns/1/confirm", nil)
	approved := do(t, h, http.MethodPost, "/api/sessions/"+id+"/approve",
		map[string]string{"operator": "alice", "note": "ok"})
	if approved["status"] != "approved" {
		t.Fatalf("status = %v", approved["status"])
	}

	// A second approval must conflict.
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+id+"/approve", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second approval code = %d", rec.Code)
	}

	archive := do(t, h, http.MethodGet, "/api/archives/"+id, nil)
	if archive["sessionArchive"] == "" {
		t.Fatalf("archive path missing: %+v", archive)
	}
}

func TestBadRowsEndpoint(t *testing.T) {
	h, _ := newTestServer(t)
	created := do(t, h, http.MethodPost, "/api/sessions", map[string]string{"file": "f.csv"})
	id := created["id"].(string)
	req := httptest.NewRequest(http.MethodGet, "/api/sessions/"+id+"/badrows", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d body=%s", rec.Code, rec.Body.String())
	}
}
