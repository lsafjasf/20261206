package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"toolplan/internal/domain"
)

type executeRequest struct {
	ApprovalID string `json:"approval_id"`
}

type executeResponse struct {
	State              string                `json:"state"`
	AutomaticFallback  bool                  `json:"automatic_fallback"`
	AllowedNextActions []string              `json:"allowed_next_actions"`
	Failure            *domain.FailureRecord `json:"failure,omitempty"`
	Plan               *domain.Plan          `json:"plan"`
}

func (s *Server) executePlan(w http.ResponseWriter, request *http.Request) {
	var body executeRequest
	if err := decodeOptionalJSON(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	plan, err := s.store.LoadPlan(request.PathValue("id"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "plan_not_found", "plan does not exist")
			return
		}
		writeError(w, http.StatusBadRequest, "load_failed", err.Error())
		return
	}
	if plan.State != domain.PlanApproved || plan.Approval == nil || plan.Approval.Decision != "approved" {
		writeError(w, http.StatusConflict, "plan_not_approved",
			fmt.Sprintf("plan state %q is not approved for execution; no tool was invoked", plan.State))
		return
	}
	approval := plan.Approval
	if body.ApprovalID != "" && body.ApprovalID != approval.ID {
		writeError(w, http.StatusConflict, "approval_mismatch", "supplied approval_id does not match the active approval")
		return
	}
	if approval.ToolID != plan.Decision.SelectedToolID ||
		approval.ToolVersion != plan.Decision.SelectedToolVersion {
		writeError(w, http.StatusConflict, "approval_target_mismatch",
			"active approval does not match the selected tool version; no tool was invoked")
		return
	}
	candidate, found := selectedCandidate(plan)
	if !found {
		writeError(w, http.StatusConflict, "selected_candidate_missing",
			"the approved tool is not present in the plan candidates; no tool was invoked")
		return
	}

	now := s.now().UTC()
	selectedID := plan.Decision.SelectedToolID
	expectedVersion := plan.Decision.SelectedToolVersion
	required := candidate.Permissions
	user, userFound := s.mock.User(plan.Actor)
	permissions := []string(nil)
	if userFound {
		permissions = user.Permissions
	}
	checks := permissionChecks(required, permissions, now)
	tool, toolFound := s.mock.Tool(selectedID)

	execution := domain.ExecutionRecord{
		ID:               newID("execution"),
		ApprovalID:       approval.ID,
		ToolID:           selectedID,
		ToolVersion:      expectedVersion,
		Status:           "failed",
		StartedAt:        now,
		FinishedAt:       now,
		PermissionChecks: checks,
	}

	var failureCode, failureMessage string
	switch {
	case !userFound:
		failureCode = "actor_missing"
		failureMessage = fmt.Sprintf("actor %q is no longer in the local mock user registry", plan.Actor)
	case !toolFound:
		failureCode = "preferred_tool_unavailable"
		failureMessage = fmt.Sprintf("preferred tool %s is no longer available", selectedID)
	case tool.Version != expectedVersion:
		execution.ToolVersion = tool.Version
		failureCode = "preferred_tool_version_changed"
		failureMessage = fmt.Sprintf("preferred tool %s is now version %s; approved version was %s",
			selectedID, tool.Version, expectedVersion)
	case len(missingPermissions(checks)) > 0:
		failureCode = "permission_revoked"
		failureMessage = "current permissions are missing " + joinComma(missingPermissions(checks))
	}

	if failureCode != "" {
		failure, err := s.persistFailure(plan, execution, checks, nil, failureCode, failureMessage, permissions)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "persist_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusConflict, executeResponse{
			State:              domain.PlanPendingConfirmation,
			AutomaticFallback:  false,
			AllowedNextActions: failureNextActions(),
			Failure:            failure,
			Plan:               plan,
		})
		return
	}

	mockResponse := s.mock.Execute(selectedID, expectedVersion, plan.Request.Parameters, permissions)
	execution.FinishedAt = s.now().UTC()
	execution.MockResponse = &mockResponse
	if len(mockResponse.PermissionChecks) > 0 {
		execution.PermissionChecks = mockResponse.PermissionChecks
	}
	if mockResponse.Status != domain.MockOK {
		failure, err := s.persistFailure(plan, execution, execution.PermissionChecks,
			&mockResponse, "mock_"+mockResponse.Status, mockResponse.Message, permissions)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "persist_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusConflict, executeResponse{
			State:              domain.PlanPendingConfirmation,
			AutomaticFallback:  false,
			AllowedNextActions: failureNextActions(),
			Failure:            failure,
			Plan:               plan,
		})
		return
	}

	execution.Status = "completed"
	execution.Result = mockResponse.Output
	plan.State = domain.PlanCompleted
	plan.Execution = &execution
	plan.UpdatedAt = execution.FinishedAt
	plan.History = append(plan.History, domain.HistoryEvent{
		At:      execution.FinishedAt,
		Type:    "execution_completed",
		Message: fmt.Sprintf("Executed approved tool %s %s", selectedID, expectedVersion),
	})
	if err := s.store.SavePlan(plan); err != nil {
		writeError(w, http.StatusInternalServerError, "persist_failed", err.Error())
		return
	}
	audit := domain.AuditRecord{
		ID:          newID("audit"),
		At:          execution.FinishedAt,
		Type:        "execution_completed",
		Actor:       plan.Actor,
		PlanID:      plan.ID,
		ToolID:      selectedID,
		ToolVersion: expectedVersion,
		Rationale:   plan.Decision.Rationale,
		Approval:    approval,
		Details: map[string]any{
			"execution_id":        execution.ID,
			"permission_snapshot": permissions,
			"permission_checks":   execution.PermissionChecks,
		},
	}
	if err := s.store.AppendAudit(audit); err != nil {
		writeError(w, http.StatusInternalServerError, "audit_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, executeResponse{
		State:              domain.PlanCompleted,
		AutomaticFallback:  false,
		AllowedNextActions: []string{},
		Plan:               plan,
	})
}

func (s *Server) persistFailure(
	plan *domain.Plan,
	execution domain.ExecutionRecord,
	checks []domain.PermissionCheck,
	mockResponse *domain.MockResponse,
	code, message string,
	permissions []string,
) (*domain.FailureRecord, error) {
	now := s.now().UTC()
	execution.FinishedAt = now
	execution.Status = "failed"
	execution.FailureCode = code
	execution.PermissionChecks = checks
	execution.MockResponse = mockResponse

	failure := &domain.FailureRecord{
		ID:                 newID("failure"),
		PlanID:             plan.ID,
		CreatedAt:          now,
		Stage:              failureStage(code),
		Code:               code,
		Message:            message,
		ToolID:             execution.ToolID,
		ToolVersion:        execution.ToolVersion,
		ExpectedVersion:    plan.Decision.SelectedToolVersion,
		ApprovalID:         execution.ApprovalID,
		PermissionSnapshot: append([]string(nil), permissions...),
		PermissionChecks:   checks,
		MockResponse:       mockResponse,
		AutomaticFallback:  false,
		StateAfter:         domain.PlanPendingConfirmation,
	}

	plan.State = domain.PlanPendingConfirmation
	plan.Approval = nil
	plan.Execution = &execution
	plan.UpdatedAt = now
	plan.History = append(plan.History, domain.HistoryEvent{
		At:      now,
		Type:    "execution_failed",
		Message: fmt.Sprintf("Execution stopped without fallback: %s (%s)", message, code),
	})

	if err := s.store.SavePlan(plan); err != nil {
		return nil, err
	}
	if err := s.store.AppendFailure(*failure); err != nil {
		return nil, err
	}
	if err := s.store.AppendAudit(domain.AuditRecord{
		ID:          newID("audit"),
		At:          now,
		Type:        "execution_failed",
		Actor:       plan.Actor,
		PlanID:      plan.ID,
		ToolID:      execution.ToolID,
		ToolVersion: execution.ToolVersion,
		Rationale:   plan.Decision.Rationale,
		Details: map[string]any{
			"failure_id":          failure.ID,
			"failure_code":        code,
			"automatic_fallback":  false,
			"permission_snapshot": permissions,
			"permission_checks":   checks,
		},
	}); err != nil {
		return nil, err
	}
	return failure, nil
}

func selectedCandidate(plan *domain.Plan) (domain.Candidate, bool) {
	for _, candidate := range plan.Candidates {
		if candidate.ToolID == plan.Decision.SelectedToolID &&
			candidate.ToolVersion == plan.Decision.SelectedToolVersion {
			return candidate, true
		}
	}
	return domain.Candidate{}, false
}

func failureStage(code string) string {
	if code == "mock_"+domain.MockCapabilityDegraded ||
		code == "mock_"+domain.MockPermissionDenied ||
		code == "mock_"+domain.MockUnavailable {
		return "mock"
	}
	return "preflight"
}

func failureNextActions() []string {
	return []string{
		"reapprove_the_same_tool_version",
		"create_a_new_plan_to_choose_another_tool",
	}
}

func joinComma(values []string) string {
	if len(values) == 0 {
		return ""
	}
	out := values[0]
	for _, value := range values[1:] {
		out += ", " + value
	}
	return out
}
