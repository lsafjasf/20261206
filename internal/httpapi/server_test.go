package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/httpapi"
	"rewriteguard/internal/service"
)

func newServer(t *testing.T) *httpapi.Server {
	t.Helper()
	svc, err := service.New(service.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return httpapi.New(svc, nil)
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestMockSnapshotQueryAndArchiveFlow(t *testing.T) {
	srv := newServer(t)
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodGet, "/mock/queries", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("mock queries status = %d: %s", rec.Code, rec.Body)
	}
	var mockBody struct {
		Count   int              `json:"count"`
		Source  string           `json:"source"`
		Queries []map[string]any `json:"queries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mockBody); err != nil {
		t.Fatal(err)
	}
	if mockBody.Count < 4 || mockBody.Source != "local-mock" {
		t.Fatalf("unexpected mock listing: %+v", mockBody)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/snapshots", map[string]any{"mock_id": "amb-scope-phone"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create snapshot status = %d: %s", rec.Code, rec.Body)
	}
	var record domain.SnapshotRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Status != domain.SnapshotReady {
		t.Fatalf("snapshot status = %s", record.Status)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/snapshots/"+record.Snapshot.ID+"/query", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("query status = %d: %s", rec.Code, rec.Body)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatal(err)
	}
	if _, merged := top["results"]; merged {
		t.Fatalf("query response contains source-less merged results: %s", rec.Body)
	}
	if _, grouped := top["results_by_source"]; !grouped {
		t.Fatalf("query response lacks results_by_source: %s", rec.Body)
	}
	var group domain.RecallGroup
	if err := json.Unmarshal(rec.Body.Bytes(), &group); err != nil {
		t.Fatal(err)
	}
	if group.MergeMode != "per_source" || len(group.Sources) != 3 {
		t.Fatalf("unexpected grouping: %+v", group)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/snapshots/"+record.Snapshot.ID+"/selections", map[string]any{
		"rewrite_id": "rw-02-scope_widen",
		"operator":   "reviewer",
		"rationale":  "all original filters and negations remain explicit",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("selection status = %d: %s", rec.Code, rec.Body)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/archive/verify", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify status = %d: %s", rec.Code, rec.Body)
	}
	var verification domain.ArchiveVerification
	if err := json.Unmarshal(rec.Body.Bytes(), &verification); err != nil {
		t.Fatal(err)
	}
	if !verification.Valid || verification.Selections != 1 {
		t.Fatalf("verification = %+v", verification)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/snapshots/"+record.Snapshot.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot view status = %d: %s", rec.Code, rec.Body)
	}
	var view map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"snapshot", "recall", "selections", "archive_record"} {
		if _, ok := view[key]; !ok {
			t.Fatalf("snapshot view missing %s: %s", key, rec.Body)
		}
	}
}

func TestStoppedSnapshotReturnsConflictWithInvalidations(t *testing.T) {
	srv := newServer(t)
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodPost, "/api/snapshots", map[string]any{"mock_id": "amb-neg-nuts"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body)
	}
	var record domain.SnapshotRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Status != domain.SnapshotStopped {
		t.Fatalf("status = %s", record.Status)
	}
	if len(domain.Invalidations(record.Rewrites)) == 0 {
		t.Fatal("stopped snapshot has no invalidation")
	}

	rec = doJSON(t, h, http.MethodPost, "/api/snapshots/"+record.Snapshot.ID+"/query", map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("query status = %d: %s", rec.Code, rec.Body)
	}
	var errBody struct {
		Error struct {
			Code          string                `json:"code"`
			Message       string                `json:"message"`
			Invalidations []domain.Invalidation `json:"invalidations"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if errBody.Error.Code != "execution_stopped" || len(errBody.Error.Invalidations) == 0 {
		t.Fatalf("unexpected error body: %s", rec.Body)
	}
	if errBody.Error.Invalidations[0].Code != domain.CodeNegationLost {
		t.Fatalf("invalidation code = %s", errBody.Error.Invalidations[0].Code)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/snapshots/"+record.Snapshot.ID+"/query", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("GET query status = %d: %s", rec.Code, rec.Body)
	}
	rec = doJSON(t, h, http.MethodPost, "/api/snapshots/"+record.Snapshot.ID+"/selections", map[string]any{
		"rewrite_id": "rw-01-synonym_expand", "operator": "reviewer", "rationale": "should still stop",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("selection on stopped status = %d: %s", rec.Code, rec.Body)
	}
}

func TestRequestErrorsAndInvalidSource(t *testing.T) {
	srv := newServer(t)
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodPost, "/api/snapshots", map[string]any{"mock_id": "missing"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown mock status = %d: %s", rec.Code, rec.Body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/snapshots", bytes.NewBufferString("{"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d: %s", rec.Code, rec.Body)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/snapshots", map[string]any{"mock_id": "amb-scope-phone"})
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	var record domain.SnapshotRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &record)
	rec = doJSON(t, h, http.MethodPost, "/api/query", map[string]any{
		"snapshot_id": record.Snapshot.ID,
		"sources":     []string{"rw-03-negation_relax"},
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid source status = %d: %s", rec.Code, rec.Body)
	}
}
