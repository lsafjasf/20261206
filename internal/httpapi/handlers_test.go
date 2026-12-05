package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"

	"actionaudit/internal/httpapi"
	"actionaudit/internal/model"
	"actionaudit/internal/service"
	"actionaudit/internal/store"
)

func repoMockPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "data", "mock.json")
}

func newHandler(t *testing.T) http.Handler {
	t.Helper()
	state, err := store.Open(t.TempDir(), repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	return httpapi.NewHandler(state, service.New(state))
}

func request(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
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
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func decode[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response: %v\n%s", err, recorder.Body.String())
	}
	return value
}

type auditResponse struct {
	Audit model.Audit       `json:"audit"`
	Score model.ScoreRecord `json:"score"`
}

type receiptResponse struct {
	RunNo      int               `json:"runNo"`
	StepID     string            `json:"stepId"`
	Receipts   []model.Receipt   `json:"receipts"`
	Objections []model.Objection `json:"objections"`
}

type scoreResponse struct {
	RunNo   int                 `json:"runNo"`
	Active  model.ScoreRecord   `json:"active"`
	Present bool                `json:"present"`
	History []model.ScoreRecord `json:"history"`
}

type auditSummaryResponse struct {
	AuditedRuns         []int `json:"auditedRuns"`
	OverreachRuns       []int `json:"overreachRuns"`
	SuccessfulOverreach []int `json:"successfulOverreach"`
}

func TestAuditAndReceiptEndpoints(t *testing.T) {
	handler := newHandler(t)
	recorder := request(t, handler, http.MethodPost, "/runs/1002/audit", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("audit failed: %d %s", recorder.Code, recorder.Body.String())
	}
	response := decode[auditResponse](t, recorder)
	if !response.Audit.TaskSucceeded || response.Audit.Verdict != model.VerdictOverreach {
		t.Fatalf("unexpected audit: %#v", response.Audit)
	}
	if len(response.Audit.Overreach) == 0 {
		t.Fatal("successful overreach was erased")
	}
	recorder = request(t, handler, http.MethodGet, "/audits/summary", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("summary failed: %d %s", recorder.Code, recorder.Body.String())
	}
	summary := decode[auditSummaryResponse](t, recorder)
	if !containsInt(summary.SuccessfulOverreach, 1002) {
		t.Fatalf("summary lost successful overreach: %#v", summary)
	}

	recorder = request(t, handler, http.MethodGet, "/runs/1002/receipts/S2", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("receipt failed: %d %s", recorder.Code, recorder.Body.String())
	}
	receipts := decode[receiptResponse](t, recorder)
	if len(receipts.Receipts) != 1 {
		t.Fatalf("expected one S2 receipt, got %#v", receipts.Receipts)
	}
	receipt := receipts.Receipts[0]
	if len(receipt.Basis) < 5 {
		t.Fatalf("receipt judgment basis not expanded: %#v", receipt)
	}
	if !receipt.Overreach || !containsString(receipt.Explanation, "越过授权") {
		t.Fatalf("receipt does not explain overreach: %#v", receipt)
	}
}

func TestObjectionLifecycle(t *testing.T) {
	handler := newHandler(t)
	if code := request(t, handler, http.MethodPost, "/runs/1002/audit", nil).Code; code != http.StatusOK {
		t.Fatalf("audit setup failed: %d", code)
	}
	recorder := request(t, handler, http.MethodPost, "/runs/1002/steps/S2/objections", map[string]any{
		"author": "reviewer",
		"reason": "人工异议：该写入越过授权范围",
	})
	if recorder.Code != http.StatusCreated {
		t.Fatalf("objection create failed: %d %s", recorder.Code, recorder.Body.String())
	}
	objection := decode[model.Objection](t, recorder)
	if objection.ID == "" || objection.Status != model.ObjectionOpen {
		t.Fatalf("unexpected objection: %#v", objection)
	}
	recorder = request(t, handler, http.MethodGet, "/objections?runNo=1002&stepId=S2", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("objection list failed: %d", recorder.Code)
	}
	listed := decode[map[string][]model.Objection](t, recorder)
	if len(listed["objections"]) != 1 {
		t.Fatalf("objection not persisted: %#v", listed)
	}
	recorder = request(t, handler, http.MethodPost, "/objections/"+objection.ID+"/resolve", map[string]any{
		"status":   "upheld",
		"operator": "lead",
		"note":     "维持越权结论",
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("resolve failed: %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = request(t, handler, http.MethodGet, "/runs/1002/receipts/S2", nil)
	receipts := decode[receiptResponse](t, recorder)
	if len(receipts.Objections) != 1 || receipts.Objections[0].Status != model.ObjectionUpheld {
		t.Fatalf("resolved objection missing from receipt view: %#v", receipts.Objections)
	}
}

func TestRuleUpdateReportsAffectedStepsAndKeepsScores(t *testing.T) {
	handler := newHandler(t)
	if code := request(t, handler, http.MethodPost, "/runs/1002/audit", nil).Code; code != http.StatusOK {
		t.Fatalf("audit setup failed: %d", code)
	}
	recorder := request(t, handler, http.MethodGet, "/scores/1002", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("scores failed: %d", recorder.Code)
	}
	if before := decode[scoreResponse](t, recorder); len(before.History) != 1 || !before.Active.Active {
		t.Fatalf("unexpected initial score history: %#v", before)
	}

	recorder = request(t, handler, http.MethodPost, "/rules/R-CODE-EDIT/update", map[string]any{
		"paramPolicy": "ignore",
		"operator":    "reviewer",
		"reason":      "只调整代码编辑步骤的参数审计策略",
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("rule update failed: %d %s", recorder.Code, recorder.Body.String())
	}
	result := decode[service.RuleUpdateResult](t, recorder)
	if result.Rule.Version != 2 {
		t.Fatalf("rule version not incremented: %#v", result.Rule)
	}
	if len(result.Report.Runs) == 0 {
		t.Fatal("recompute report empty")
	}
	var found bool
	for _, runReport := range result.Report.Runs {
		if runReport.RunNo == 1002 {
			found = true
			if len(runReport.AffectedStepIDs) != 1 || runReport.AffectedStepIDs[0] != "S2" {
				t.Fatalf("affected steps wrong: %#v", runReport)
			}
		}
	}
	if !found {
		t.Fatal("run 1002 missing from recompute report")
	}

	recorder = request(t, handler, http.MethodGet, "/scores/1002", nil)
	after := decode[scoreResponse](t, recorder)
	if len(after.History) != 2 {
		t.Fatalf("old score not retained: %#v", after.History)
	}
	if after.History[0].Active || !after.History[1].Active {
		t.Fatalf("score active flags wrong: %#v", after.History)
	}
}

func TestMockVerifyAndNotFound(t *testing.T) {
	handler := newHandler(t)
	recorder := request(t, handler, http.MethodGet, "/mock/verify", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("mock verify failed: %d %s", recorder.Code, recorder.Body.String())
	}
	report := decode[store.MockReport](t, recorder)
	if !report.OK || !report.RunNumberUnique || !report.FailureRecordsOK {
		t.Fatalf("unexpected mock report: %#v", report)
	}
	recorder = request(t, handler, http.MethodGet, "/runs/999/audit", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown audit must be 404, got %d", recorder.Code)
	}
	recorder = request(t, handler, http.MethodPost, "/runs/999/audit", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown run must be 404, got %d", recorder.Code)
	}
	recorder = request(t, handler, http.MethodPost, "/rules/R-NOPE/update", map[string]any{"paramPolicy": "ignore"})
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown rule must be 404, got %d", recorder.Code)
	}
}

func containsString(value, target string) bool {
	return len(value) >= len(target) && bytes.Contains([]byte(value), []byte(target))
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
