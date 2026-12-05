package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"designspec/internal/api"
	"designspec/internal/dataset"
)

func newTestServer(t *testing.T, dir string) http.Handler {
	t.Helper()
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	return api.New(ds, dir).Handler()
}

func getJSON(t *testing.T, h http.Handler, path string, dst any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode %s (status %d): %v\nbody: %s", path, rec.Code, err, rec.Body.String())
	}
	return rec.Code
}

func TestHealthAndComponents(t *testing.T) {
	h := newTestServer(t, "")
	var health map[string]any
	if code := getJSON(t, h, "/healthz", &health); code != http.StatusOK {
		t.Fatalf("health status=%d", code)
	}
	if health["service"] != "designspec-retrieval" {
		t.Fatalf("unexpected health: %+v", health)
	}
	var comps struct {
		Components []struct {
			ComponentID string   `json:"component_id"`
			Versions    []string `json:"versions"`
		} `json:"components"`
	}
	if code := getJSON(t, h, "/api/v1/components", &comps); code != http.StatusOK {
		t.Fatalf("components status=%d", code)
	}
	if len(comps.Components) != 5 {
		t.Fatalf("expected 5 components, got %d", len(comps.Components))
	}
}

func TestRetrieveEndpoint(t *testing.T) {
	h := newTestServer(t, "")
	var res struct {
		TraceID string `json:"trace_id"`
		Summary struct {
			CurrentExcerpts int `json:"current_excerpts"`
			ExpiredItems    int `json:"expired_items"`
		} `json:"summary"`
		Excerpts []struct {
			EvidenceID  string `json:"evidence_id"`
			ComponentID string `json:"component_id"`
		} `json:"excerpts"`
	}
	code := getJSON(t, h, "/api/v1/retrieve?component_id=icon-button&as_of=2026-12-06", &res)
	if code != http.StatusOK {
		t.Fatalf("retrieve status=%d", code)
	}
	if res.Summary.CurrentExcerpts != 3 || res.Summary.ExpiredItems != 2 {
		t.Fatalf("unexpected summary: %+v", res.Summary)
	}
	for _, e := range res.Excerpts {
		if e.ComponentID != "icon-button" {
			t.Fatalf("leakage via HTTP: %s", e.ComponentID)
		}
	}

	var errBody map[string]any
	if code := getJSON(t, h, "/api/v1/retrieve?component_id=missing", &errBody); code != http.StatusNotFound {
		t.Fatalf("unknown component should 404, got %d", code)
	}
	if code := getJSON(t, h, "/api/v1/retrieve", &errBody); code != http.StatusBadRequest {
		t.Fatalf("missing component_id should 400, got %d", code)
	}
}

func TestRecheckAndValidationEndpoints(t *testing.T) {
	h := newTestServer(t, "")
	var rc struct {
		Summary struct {
			RecheckRequired int `json:"recheck_required"`
			TotalCheckItems int `json:"total_check_items"`
		} `json:"summary"`
	}
	code := getJSON(t, h, "/api/v1/pages/recheck?component_id=button&from=1.4.0&to=2.0.0&as_of=2026-12-06", &rc)
	if code != http.StatusOK {
		t.Fatalf("recheck status=%d", code)
	}
	if rc.Summary.RecheckRequired != 2 || rc.Summary.TotalCheckItems != 7 {
		t.Fatalf("unexpected recheck summary: %+v", rc.Summary)
	}

	var drafts struct {
		Invalid int `json:"invalid"`
		Valid   int `json:"valid"`
	}
	if code := getJSON(t, h, "/api/v1/validate/drafts?as_of=2026-12-06", &drafts); code != http.StatusOK {
		t.Fatalf("validate drafts status=%d", code)
	}
	if drafts.Invalid != 3 || drafts.Valid != 3 {
		t.Fatalf("unexpected draft counts: %+v", drafts)
	}
}

func TestSnapshotBuildEndpointWritesFiles(t *testing.T) {
	dir := t.TempDir()
	h := newTestServer(t, dir)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/snapshots/build?as_of=2026-12-06", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("build status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK           bool   `json:"ok"`
		SnapshotPath string `json:"snapshot_path"`
		SnapshotSHA  string `json:"snapshot_sha256"`
		Document     struct {
			Digest string `json:"digest"`
		} `json:"snapshot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || !strings.HasPrefix(resp.Document.Digest, "sha256:") || resp.SnapshotSHA == "" {
		t.Fatalf("unexpected build response: %+v", resp)
	}
	if _, err := os.ReadFile(resp.SnapshotPath); err != nil {
		t.Fatalf("snapshot file not written: %v", err)
	}
}
