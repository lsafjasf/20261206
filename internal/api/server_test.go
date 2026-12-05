package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"deadlockctl/internal/coordinator"
)

func newTestServer(t *testing.T) (*Server, *coordinator.JSONStore) {
	t.Helper()
	store, err := coordinator.NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine := coordinator.New(store)
	return NewServer(engine, store), store
}

func post(t *testing.T, h http.Handler, path string, body any) (*httptest.ResponseRecorder, Envelope) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return rec, env
}

func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, Envelope) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return rec, env
}

func TestDeadlockEndToEnd(t *testing.T) {
	server, _ := newTestServer(t)

	post(t, server.Mux, "/api/v1/tasks", map[string]any{
		"id": "a", "caller": map[string]string{"service": "billing", "request_id": "ra"}})
	post(t, server.Mux, "/api/v1/tasks", map[string]any{
		"id": "b", "caller": map[string]string{"service": "inventory", "request_id": "rb"}})

	post(t, server.Mux, "/api/v1/tasks/a/leases", map[string]any{"lease": "l1"})
	post(t, server.Mux, "/api/v1/tasks/b/leases", map[string]any{"lease": "l2"})
	post(t, server.Mux, "/api/v1/tasks/a/leases", map[string]any{"lease": "l2", "reason": "a->b"})

	rec, env := post(t, server.Mux, "/api/v1/tasks/b/leases",
		map[string]any{"lease": "l1", "reason": "b->a"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	if env.Kind != "deadlock" || env.Version == 0 {
		t.Fatalf("env = %+v", env)
	}
	if rec.Header().Get("X-State-Version") == "" {
		t.Fatal("missing X-State-Version header")
	}

	rec, env = get(t, server.Mux, "/api/v1/deadlocks")
	if rec.Code != http.StatusConflict {
		t.Fatalf("deadlocks status = %d", rec.Code)
	}
	var report struct {
		Deadlocked bool `json:"deadlocked"`
	}
	if err := json.Unmarshal(env.Data, &report); err != nil || !report.Deadlocked {
		t.Fatalf("deadlock report = %s err=%v", env.Data, err)
	}

	rec, cancelEnv := post(t, server.Mux, "/api/v1/tasks/a/cancel",
		map[string]string{"detail": "break cycle"})
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec, env = get(t, server.Mux, "/api/v1/snapshots/"+strconv.Itoa(cancelEnv.Version))
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot fetch status = %d", rec.Code)
	}
	rec, _ = get(t, server.Mux, "/api/v1/resolutions")
	if rec.Code != http.StatusOK {
		t.Fatalf("resolutions status = %d", rec.Code)
	}
}

func TestIllegalResumeRejected(t *testing.T) {
	server, _ := newTestServer(t)
	post(t, server.Mux, "/api/v1/tasks", map[string]any{
		"id": "t", "caller": map[string]string{"service": "s"}})
	rec, _ := post(t, server.Mux, "/api/v1/tasks/t/checkpoints",
		map[string]any{"safe": false, "detail": "unsafe"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkpoint status = %d", rec.Code)
	}

	_, taskEnv := get(t, server.Mux, "/api/v1/tasks/t")
	var cp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(taskEnv.Data, &cp); err != nil {
		t.Fatal(err)
	}
	rec, env := post(t, server.Mux, "/api/v1/tasks/t/resume",
		map[string]string{"checkpoint_id": cp.ID})
	if rec.Code != http.StatusUnprocessableEntity || env.Error == nil {
		t.Fatalf("resume status = %d env=%+v", rec.Code, env)
	}
}
