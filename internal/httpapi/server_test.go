package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"datasentinel/internal/domain"
	"datasentinel/internal/service"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	base := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		base = base.Add(time.Second)
		return base
	}
	svc := service.New(t.TempDir(), clock)
	svc.Store.AddBenchmark(&domain.Benchmark{
		ID: "bench-1", Name: "Bench", SampleIDs: []string{"online-1"},
	})
	if _, _, err := svc.Ingest(service.IngestRequest{
		ID: "train-1", Origin: domain.OriginTraining, Language: "en",
		Content: "the quick brown fox jumps over the lazy dog while the morning sun rises",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Ingest(service.IngestRequest{
		ID: "online-1", Origin: domain.OriginOnline, Language: "en", BenchmarkID: "bench-1",
		Content: "the rapid chestnut vixen leaps across the sluggish hound while the morning sun rises",
	}); err != nil {
		t.Fatal(err)
	}
	return NewServer(svc).Handler()
}

func do(t *testing.T, h http.Handler, method, path, role, body string) (int, Envelope) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var env Envelope
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("invalid JSON envelope: %v", err)
		}
	}
	return rec.Code, env
}

func TestEnvelopeCarriesModelVersion(t *testing.T) {
	h := newTestServer(t)
	status, env := do(t, h, http.MethodGet, "/api/v1/clusters", "auditor", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if env.APIVersion != "v1" || env.Model.Name == "" || env.Role != "auditor" {
		t.Fatalf("versioned envelope incomplete: %+v", env)
	}
}

func TestRoleEnforcement(t *testing.T) {
	h := newTestServer(t)

	if status, _ := do(t, h, http.MethodGet, "/api/v1/clusters", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("missing role: got %d, want 401", status)
	}
	body := `{"reason":"x"}`
	if status, env := do(t, h, http.MethodPost,
		"/api/v1/clusters/cluster-train-1/withdraw", "viewer", body); status != http.StatusForbidden {
		t.Fatalf("viewer withdraw: got %d, want 403 (err=%v)", status, env.Error)
	}
}

func TestWithdrawAndNotifyOverHTTP(t *testing.T) {
	h := newTestServer(t)
	status, env := do(t, h, http.MethodPost,
		"/api/v1/clusters/cluster-train-1/withdraw", "operator",
		`{"reason":"confirmed leak","actor":"tester"}`)
	if status != http.StatusOK {
		t.Fatalf("withdraw status = %d env=%+v", status, env.Error)
	}

	status, notes := do(t, h, http.MethodGet, "/api/v1/notifications", "operator", "")
	if status != http.StatusOK || len(notes.Data.(map[string]any)["notifications"].([]any)) != 1 {
		t.Fatalf("expected one benchmark notification, status=%d", status)
	}
}

func TestExportEndpointWritesJSON(t *testing.T) {
	h := newTestServer(t)
	status, env := do(t, h, http.MethodPost, "/api/v1/exports", "auditor", "")
	if status != http.StatusCreated {
		t.Fatalf("export status = %d", status)
	}
	file := env.Data.(map[string]any)["file"].(string)
	if !strings.HasSuffix(file, ".json") {
		t.Fatalf("export must point at a JSON file, got %s", file)
	}
}
