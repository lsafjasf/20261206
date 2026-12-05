package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"toolplan/internal/domain"
	"toolplan/internal/mock"
	"toolplan/internal/store"
)

type testEnv struct {
	server *httptest.Server
	store  *store.Store
	mock   *mock.Mock
}

func TestPlanApprovalExecutionArtifacts(t *testing.T) {
	env := newTestEnv(t)
	plan := env.createPlan(t, "alice", map[string]any{
		"goal":       "look up a document safely",
		"capability": "docs.lookup",
		"budget":     2.0,
	})

	if plan.State != domain.PlanPendingConfirmation {
		t.Fatalf("state = %s, want pending_confirmation", plan.State)
	}
	if plan.Decision.SelectedToolID != "docs.search" ||
		plan.Decision.SelectedToolVersion != "1.4.2" {
		t.Fatalf("selection = %s %s", plan.Decision.SelectedToolID, plan.Decision.SelectedToolVersion)
	}
	if len(plan.Candidates) != 2 || len(plan.Comparisons) != 1 {
		t.Fatalf("candidates=%d comparisons=%d", len(plan.Candidates), len(plan.Comparisons))
	}
	if plan.Decision.Rationale == "" {
		t.Fatal("selection rationale is missing")
	}

	rawPlan, err := os.ReadFile(plan.PlanFile)
	if err != nil {
		t.Fatalf("read plan file: %v", err)
	}
	var persisted domain.Plan
	if err := json.Unmarshal(rawPlan, &persisted); err != nil {
		t.Fatalf("decode plan file: %v", err)
	}
	if persisted.Decision.Rationale != plan.Decision.Rationale ||
		persisted.Decision.SelectedToolVersion != "1.4.2" {
		t.Fatal("JSON plan file did not preserve rationale and pinned tool version")
	}

	replay := env.getJSON(t, "/api/v1/plans/"+plan.ID+"/replay")
	var replayBody replayResponse
	if err := json.Unmarshal(replay, &replayBody); err != nil {
		t.Fatalf("decode replay: %v", err)
	}
	if replayBody.ReplaySHA256 == "" || len(replayBody.Candidates) != 2 ||
		len(replayBody.Comparisons) != 1 {
		t.Fatalf("replay omitted candidates/differences: %+v", replayBody)
	}

	approved := env.approve(t, plan.ID, map[string]any{
		"approver":     "alice",
		"decision":     "approved",
		"tool_id":      "docs.search",
		"tool_version": "1.4.2",
		"note":         "read-only lookup reviewed",
	})
	if approved.State != domain.PlanApproved || approved.Approval == nil {
		t.Fatalf("approved plan state=%s approval=%+v", approved.State, approved.Approval)
	}
	if len(approved.ApprovalHistory) != 1 {
		t.Fatalf("approval history = %+v", approved.ApprovalHistory)
	}
	if approved.Approval.ToolVersion != "1.4.2" || approved.Approval.Note == "" {
		t.Fatalf("approval record = %+v", approved.Approval)
	}

	executed := env.execute(t, plan.ID, map[string]any{"approval_id": approved.Approval.ID}, http.StatusOK)
	if executed.State != domain.PlanCompleted || executed.Failure != nil {
		t.Fatalf("execution response = %+v", executed)
	}
	if executed.Plan.Execution == nil || executed.Plan.Execution.Status != "completed" {
		t.Fatalf("execution record = %+v", executed.Plan.Execution)
	}
	if env.mock.Calls("docs.search") != 1 || env.mock.Calls("docs.reindex") != 0 {
		t.Fatalf("mock calls search=%d reindex=%d", env.mock.Calls("docs.search"), env.mock.Calls("docs.reindex"))
	}

	audit := env.store.Audit()
	var approvedAudit, completedAudit bool
	for _, record := range audit {
		if record.Type == "plan_approved" && record.Approval != nil &&
			record.Approval.ToolVersion == "1.4.2" {
			approvedAudit = true
		}
		if record.Type == "execution_completed" && record.ToolVersion == "1.4.2" {
			completedAudit = true
		}
	}
	if !approvedAudit || !completedAudit {
		t.Fatalf("audit did not preserve approval and tool version: %+v", audit)
	}
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	local := mock.New(testTools(), testUsers())
	handler := New(st, local)
	server := httptest.NewServer(handler.Handler())
	t.Cleanup(server.Close)
	return &testEnv{server: server, store: st, mock: local}
}

func (e *testEnv) createPlan(t *testing.T, actor string, body map[string]any) domain.Plan {
	t.Helper()
	status, raw := e.doJSON(t, http.MethodPost, "/api/v1/plans", actor, body)
	if status != http.StatusCreated {
		t.Fatalf("create plan status=%d body=%s", status, raw)
	}
	var plan domain.Plan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	return plan
}

func (e *testEnv) approve(t *testing.T, planID string, body map[string]any) domain.Plan {
	t.Helper()
	return e.approveAs(t, "alice", planID, body)
}

func (e *testEnv) approveAs(t *testing.T, actor, planID string, body map[string]any) domain.Plan {
	t.Helper()
	status, raw := e.doJSON(t, http.MethodPost, "/api/v1/plans/"+planID+"/approve", actor, body)
	if status != http.StatusOK {
		t.Fatalf("approve status=%d body=%s", status, raw)
	}
	var plan domain.Plan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("decode approved plan: %v", err)
	}
	return plan
}

func (e *testEnv) execute(t *testing.T, planID string, body map[string]any, wantStatus int) executeResponse {
	t.Helper()
	status, raw := e.doJSON(t, http.MethodPost, "/api/v1/plans/"+planID+"/execute", "alice", body)
	if status != wantStatus {
		t.Fatalf("execute status=%d want=%d body=%s", status, wantStatus, raw)
	}
	var response executeResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode execute response: %v", err)
	}
	return response
}

func (e *testEnv) getJSON(t *testing.T, path string) []byte {
	t.Helper()
	response, err := http.Get(e.server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status=%d body=%s", path, response.StatusCode, raw)
	}
	return raw
}

func (e *testEnv) doJSON(t *testing.T, method, path, actor string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	request, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-User-ID", actor)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	responseRaw, _ := io.ReadAll(response.Body)
	return response.StatusCode, responseRaw
}

func testTools() []domain.Tool {
	return []domain.Tool{
		{
			ID:            "docs.search",
			Version:       "1.4.2",
			Description:   "read-only lookup",
			Capabilities:  []string{"docs.lookup"},
			Permissions:   []string{"docs:read"},
			EstimatedCost: 0.35,
			Mode:          domain.ModeNormal,
			SideEffect: domain.SideEffect{
				Scope: "read_only", Targets: []string{"documents"},
			},
		},
		{
			ID:            "docs.reindex",
			Version:       "2.1.0",
			Description:   "index rebuild",
			Capabilities:  []string{"docs.lookup"},
			Permissions:   []string{"docs:read", "docs:write", "index:admin"},
			EstimatedCost: 3.8,
			Mode:          domain.ModeNormal,
			SideEffect: domain.SideEffect{
				Scope: "index_mutation", Targets: []string{"documents", "search-index"}, Irreversible: true,
			},
		},
	}
}

func testUsers() []domain.User {
	return []domain.User{
		{ID: "alice", Permissions: []string{"docs:read"}},
		{ID: "bob", Permissions: []string{"docs:read", "docs:write", "index:admin"}},
	}
}
