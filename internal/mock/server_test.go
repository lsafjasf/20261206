package mock

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	authPath := filepath.Join(dir, "auth.json")
	cfg := AuthConfig{Callers: []Caller{
		{Name: "alice", Token: "tok-a", Permissions: []string{PermReplayScores, PermReadReceipts}},
		{Name: "bob", Token: "tok-b", Permissions: []string{PermReplayDisputes}},
	}}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(authPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	receiptsPath := filepath.Join(dir, "receipts.jsonl")
	srv, err := NewServer(authPath, receiptsPath)
	if err != nil {
		t.Fatal(err)
	}
	return srv, receiptsPath
}

func do(t *testing.T, srv *Server, method, path, caller, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Caller", caller)
	req.Header.Set("X-Token", token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestReplayScoresAcceptedAndReceipted(t *testing.T) {
	srv, receiptsPath := setup(t)
	rec := do(t, srv, "POST", "/replay/scores", "alice", "tok-a",
		`[{"model":"m1","sample_id":"s1","score":0.9}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var receipt Receipt
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if !receipt.Accepted || receipt.Caller != "alice" || receipt.ItemCount != 1 {
		t.Fatalf("receipt = %+v", receipt)
	}
	data, err := os.ReadFile(receiptsPath)
	if err != nil || !strings.Contains(string(data), "alice") {
		t.Fatalf("receipts log missing entry: %q err=%v", data, err)
	}
	if len(srv.Scores) != 1 {
		t.Fatalf("scores = %+v", srv.Scores)
	}
}

func TestReplayDeniedWithoutPermission(t *testing.T) {
	srv, receiptsPath := setup(t)
	// bob lacks replay:scores.
	rec := do(t, srv, "POST", "/replay/scores", "bob", "tok-b", `[]`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	// unknown caller rejected too.
	rec = do(t, srv, "POST", "/replay/disputes", "mallory", "nope", `[]`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	data, _ := os.ReadFile(receiptsPath)
	if !strings.Contains(string(data), `"accepted":false`) {
		t.Fatalf("denied calls must leave receipts: %q", data)
	}
}

func TestReceiptsRequirePermission(t *testing.T) {
	srv, _ := setup(t)
	do(t, srv, "POST", "/replay/scores", "alice", "tok-a", `[]`)
	// bob lacks receipts:read.
	if rec := do(t, srv, "GET", "/receipts", "bob", "tok-b", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if rec := do(t, srv, "GET", "/receipts", "alice", "tok-a", ""); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
