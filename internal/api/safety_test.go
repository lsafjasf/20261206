package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"toolplan/internal/domain"
)

func TestCapabilityDegradationReturnsPendingWithoutFallback(t *testing.T) {
	env := newTestEnv(t)
	plan := env.createPlan(t, "alice", map[string]any{
		"goal":       "look up a document safely",
		"capability": "docs.lookup",
		"budget":     2.0,
	})
	approved := env.approve(t, plan.ID, map[string]any{
		"approver":     "alice",
		"decision":     "approved",
		"tool_id":      "docs.search",
		"tool_version": "1.4.2",
	})
	if approved.Approval == nil {
		t.Fatal("approval was not recorded")
	}

	status, raw := env.doJSON(t, http.MethodPost,
		"/api/v1/mock/tools/docs.search/degrade", "alice", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("degrade status=%d body=%s", status, raw)
	}

	response := env.execute(t, plan.ID, map[string]any{"approval_id": approved.Approval.ID}, http.StatusConflict)
	if response.State != domain.PlanPendingConfirmation || response.AutomaticFallback {
		t.Fatalf("state=%s automatic_fallback=%v", response.State, response.AutomaticFallback)
	}
	if response.Failure == nil {
		t.Fatal("failure record is missing")
	}
	if response.Failure.Code != "mock_capability_degraded" {
		t.Fatalf("failure code = %s", response.Failure.Code)
	}
	if response.Failure.ToolID != "docs.search" || response.Failure.ExpectedVersion != "1.4.2" {
		t.Fatalf("failed tool identity = %+v", response.Failure)
	}
	if response.Failure.MockResponse == nil ||
		response.Failure.MockResponse.Status != domain.MockCapabilityDegraded {
		t.Fatalf("mock degradation response = %+v", response.Failure.MockResponse)
	}
	for _, check := range response.Failure.PermissionChecks {
		if !check.Granted {
			t.Fatalf("permission check should be granted: %+v", check)
		}
	}
	if response.Plan.State != domain.PlanPendingConfirmation || response.Plan.Approval != nil {
		t.Fatalf("plan after failure state=%s approval=%+v", response.Plan.State, response.Plan.Approval)
	}
	if len(response.Plan.ApprovalHistory) != 1 {
		t.Fatalf("approval history was lost after failure: %+v", response.Plan.ApprovalHistory)
	}
	if env.mock.Calls("docs.search") != 1 || env.mock.Calls("docs.reindex") != 0 {
		t.Fatalf("higher-privilege tool was invoked: search=%d reindex=%d",
			env.mock.Calls("docs.search"), env.mock.Calls("docs.reindex"))
	}

	failures := env.store.Failures()
	if len(failures) != 1 || failures[0].AutomaticFallback {
		t.Fatalf("persisted failures = %+v", failures)
	}
	rawFailures := env.getJSON(t, "/api/v1/failures")
	var failuresBody struct {
		Records []domain.FailureRecord `json:"records"`
	}
	if err := json.Unmarshal(rawFailures, &failuresBody); err != nil {
		t.Fatalf("decode failures: %v", err)
	}
	if len(failuresBody.Records) != 1 ||
		failuresBody.Records[0].MockResponse == nil {
		t.Fatalf("JSON failures file = %+v", failuresBody.Records)
	}
}

func TestPermissionRevocationStopsBeforeMockAndCanBeReapproved(t *testing.T) {
	env := newTestEnv(t)
	plan := env.createPlan(t, "alice", map[string]any{
		"goal":       "look up a document",
		"capability": "docs.lookup",
	})
	approved := env.approve(t, plan.ID, map[string]any{
		"approver":     "alice",
		"decision":     "approved",
		"tool_id":      "docs.search",
		"tool_version": "1.4.2",
	})
	if approved.Approval == nil {
		t.Fatal("approval was not recorded")
	}

	status, raw := env.doJSON(t, http.MethodPut,
		"/api/v1/mock/users/alice/permissions", "alice",
		map[string]any{"permissions": []string{}})
	if status != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", status, raw)
	}

	failed := env.execute(t, plan.ID, map[string]any{}, http.StatusConflict)
	if failed.Failure == nil || failed.Failure.Code != "permission_revoked" {
		t.Fatalf("failure = %+v", failed.Failure)
	}
	if env.mock.Calls("docs.search") != 0 {
		t.Fatalf("mock was called despite revoked permission: %d", env.mock.Calls("docs.search"))
	}
	for _, check := range failed.Failure.PermissionChecks {
		if check.Granted {
			t.Fatalf("revoked permission marked granted: %+v", check)
		}
	}
	if failed.Plan.State != domain.PlanPendingConfirmation || failed.Plan.Approval != nil {
		t.Fatalf("plan did not return to pending confirmation: %+v", failed.Plan)
	}

	status, raw = env.doJSON(t, http.MethodPut,
		"/api/v1/mock/users/alice/permissions", "alice",
		map[string]any{"permissions": []string{"docs:read"}})
	if status != http.StatusOK {
		t.Fatalf("restore status=%d body=%s", status, raw)
	}
	reapproved := env.approve(t, plan.ID, map[string]any{
		"approver":     "alice",
		"decision":     "approved",
		"tool_id":      "docs.search",
		"tool_version": "1.4.2",
		"note":         "permission restored; explicit reconfirmation",
	})
	if reapproved.State != domain.PlanApproved {
		t.Fatalf("reapproved state = %s", reapproved.State)
	}
	executed := env.execute(t, plan.ID, map[string]any{}, http.StatusOK)
	if executed.State != domain.PlanCompleted || env.mock.Calls("docs.search") != 1 {
		t.Fatalf("post-reconfirmation execution = %+v calls=%d", executed, env.mock.Calls("docs.search"))
	}
}

func TestToolVersionDriftDoesNotSubstituteTheApprovedTool(t *testing.T) {
	env := newTestEnv(t)
	plan := env.createPlan(t, "alice", map[string]any{
		"goal":       "look up a document",
		"capability": "docs.lookup",
	})
	approved := env.approve(t, plan.ID, map[string]any{
		"approver":     "alice",
		"decision":     "approved",
		"tool_id":      "docs.search",
		"tool_version": "1.4.2",
	})
	if approved.Approval == nil {
		t.Fatal("approval was not recorded")
	}

	status, raw := env.doJSON(t, http.MethodPost,
		"/api/v1/mock/tools/docs.search/version", "alice",
		map[string]any{"version": "1.5.0"})
	if status != http.StatusOK {
		t.Fatalf("version drift status=%d body=%s", status, raw)
	}

	response := env.execute(t, plan.ID, map[string]any{}, http.StatusConflict)
	if response.Failure == nil || response.Failure.Code != "preferred_tool_version_changed" {
		t.Fatalf("failure = %+v", response.Failure)
	}
	if response.Failure.ToolVersion != "1.5.0" || response.Failure.ExpectedVersion != "1.4.2" {
		t.Fatalf("version mismatch record = %+v", response.Failure)
	}
	if env.mock.Calls("docs.search") != 0 || env.mock.Calls("docs.reindex") != 0 {
		t.Fatalf("tool was invoked or substituted: search=%d reindex=%d",
			env.mock.Calls("docs.search"), env.mock.Calls("docs.reindex"))
	}
}

func TestIrreversibleApprovalRequiresExplicitAcknowledgement(t *testing.T) {
	env := newTestEnv(t)
	plan := env.createPlan(t, "bob", map[string]any{
		"goal":           "rebuild the document index",
		"capability":     "docs.lookup",
		"preferred_tool": "docs.reindex",
	})
	body := map[string]any{
		"approver":     "bob",
		"decision":     "approved",
		"tool_id":      "docs.reindex",
		"tool_version": "2.1.0",
	}
	status, raw := env.doJSON(t, http.MethodPost,
		"/api/v1/plans/"+plan.ID+"/approve", "bob", body)
	if status != http.StatusBadRequest {
		t.Fatalf("approval without acknowledgement status=%d body=%s", status, raw)
	}

	body["acknowledge_irreversible"] = true
	approved := env.approveAs(t, "bob", plan.ID, body)
	if approved.Approval == nil || !approved.Approval.AcknowledgeIrreversible {
		t.Fatalf("approval acknowledgement = %+v", approved.Approval)
	}
	if approved.Approval.Approver != "bob" {
		t.Fatalf("approval actor = %s, want bob", approved.Approval.Approver)
	}
	executed := env.execute(t, plan.ID, map[string]any{}, http.StatusOK)
	if executed.State != domain.PlanCompleted ||
		env.mock.Calls("docs.reindex") != 1 ||
		env.mock.Calls("docs.search") != 0 {
		t.Fatalf("irreversible execution=%+v search=%d reindex=%d",
			executed, env.mock.Calls("docs.search"), env.mock.Calls("docs.reindex"))
	}
}
