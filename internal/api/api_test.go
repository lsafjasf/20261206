package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"reviewd/internal/api"
	"reviewd/internal/engine"
	"reviewd/internal/lease"
	"reviewd/internal/store"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return api.New(engine.New(st), lease.NewManager(), st).Mux()
}

func post(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMockRunProducesDivergenceMissingRefsAndLeaseStates(t *testing.T) {
	h := newServer(t)
	rec := post(t, h, "/v1/mock/run", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("mock run: %d %s", rec.Code, rec.Body)
	}
	var report struct {
		DivergentSamples  []string       `json:"divergentSamples"`
		MissingReferences []string       `json:"missingReferences"`
		LeaseStatus       map[string]int `json:"leaseStatus"`
		Conflicts         []string       `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.DivergentSamples) != 1 {
		t.Fatalf("want divergent sample, got %+v", report.DivergentSamples)
	}
	if len(report.MissingReferences) != 2 {
		t.Fatalf("want 2 missing references, got %+v", report.MissingReferences)
	}
	if report.LeaseStatus["active"] != 1 || report.LeaseStatus["expired"] != 1 || report.LeaseStatus["released"] != 1 {
		t.Fatalf("lease states not reconciled: %+v", report.LeaseStatus)
	}
	if len(report.Conflicts) == 0 {
		t.Fatal("mock should surface conflicts")
	}
}

func TestConflictViewShowsEvidenceAndSamplesSideBySide(t *testing.T) {
	h := newServer(t)
	post(t, h, "/v1/mock/run", "")

	rec := get(t, h, "/v1/conflicts?ruleId=rule-tone&version=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("list conflicts: %d", rec.Code)
	}
	var conflicts []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflicts); err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("version-scoped lookup failed: %+v", conflicts)
	}

	view := get(t, h, "/v1/conflicts/"+conflicts[0].ID)
	if view.Code != http.StatusOK {
		t.Fatalf("get conflict: %d", view.Code)
	}
	var body struct {
		Evidence []map[string]any `json:"evidence"`
		Samples  []map[string]any `json:"samples"`
	}
	if err := json.Unmarshal(view.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Evidence) == 0 || len(body.Samples) == 0 {
		t.Fatalf("evidence and samples must be side by side: %s", view.Body)
	}
}

func TestAdjudicationAndThresholdBatchesViaAPI(t *testing.T) {
	h := newServer(t)
	post(t, h, "/v1/mock/run", "")

	rec := post(t, h, "/v1/rules/rule-clarity/update",
		`{"fragment":"intro","level":"medium","threshold":0.9}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update rule: %d %s", rec.Code, rec.Body)
	}
	thresholds := get(t, h, "/v1/thresholds")
	if !strings.Contains(thresholds.Body.String(), `"oldThreshold":0.5`) {
		t.Fatalf("old threshold not archived: %s", thresholds.Body)
	}

	rec = post(t, h, "/v1/adjudications",
		`{"conflictId":"conflict-intro","finalLevel":"medium","note":"ok","decidedBy":"lead"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("adjudicate: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"batch":1`) {
		t.Fatalf("adjudication should land in batch 1: %s", rec.Body)
	}
}

func TestRerunEndpointOnlyTouchesDependents(t *testing.T) {
	h := newServer(t)
	post(t, h, "/v1/mock/run", "")
	post(t, h, "/v1/rules/rule-clarity/update",
		`{"fragment":"intro","level":"medium","threshold":0.9}`)

	rec := post(t, h, "/v1/rules/rule-clarity/rerun", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("rerun: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Judgments []struct {
			SampleID    string `json:"sampleId"`
			RuleVersion int    `json:"ruleVersion"`
		} `json:"judgments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, j := range body.Judgments {
		if j.RuleVersion != 2 {
			t.Fatalf("rerun must use latest version: %+v", body.Judgments)
		}
	}
	sample := get(t, h, "/v1/samples/sample-divergent")
	if strings.Count(sample.Body.String(), `"outcome"`) == 0 {
		t.Fatalf("expected appended judgments, got %s", sample.Body)
	}
}

func TestUnknownRoutesFallOutsideV1(t *testing.T) {
	h := newServer(t)
	if rec := get(t, h, "/v2/rules"); rec.Code != http.StatusNotFound {
		t.Fatalf("only /v1 is served, got %d", rec.Code)
	}
}
