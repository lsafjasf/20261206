package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"toolplan/internal/domain"
)

type approvalRequest struct {
	Approver                string `json:"approver"`
	Decision                string `json:"decision"`
	ToolID                  string `json:"tool_id"`
	ToolVersion             string `json:"tool_version"`
	Note                    string `json:"note"`
	AcknowledgeIrreversible bool   `json:"acknowledge_irreversible"`
}

func (s *Server) approvePlan(w http.ResponseWriter, request *http.Request) {
	var body approvalRequest
	if err := decodeJSON(w, request, &body); err != nil {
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
	if plan.State != domain.PlanPendingConfirmation {
		writeError(w, http.StatusConflict, "plan_not_pending", fmt.Sprintf("plan state %q cannot be approved", plan.State))
		return
	}
	if plan.Decision.SelectedToolID == "" {
		writeError(w, http.StatusConflict, "no_selected_tool", "the plan has no eligible selected tool")
		return
	}

	if body.ToolID == "" {
		body.ToolID = plan.Decision.SelectedToolID
	}
	if body.ToolVersion == "" {
		body.ToolVersion = plan.Decision.SelectedToolVersion
	}
	if body.ToolID != plan.Decision.SelectedToolID ||
		body.ToolVersion != plan.Decision.SelectedToolVersion {
		writeError(w, http.StatusConflict, "approval_target_mismatch",
			fmt.Sprintf("approval targets %s %s, plan selected %s %s",
				body.ToolID, body.ToolVersion, plan.Decision.SelectedToolID, plan.Decision.SelectedToolVersion))
		return
	}

	decision, err := normalizeApprovalDecision(body.Decision)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_decision", err.Error())
		return
	}
	approver := s.actor(request, body.Approver)
	user, ok := s.mock.User(approver)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown_approver", fmt.Sprintf("approver %q is not in the local mock user registry", approver))
		return
	}
	if decision == "approved" && plan.Decision.RequiresApproval &&
		selectedIrreversible(plan) && !body.AcknowledgeIrreversible {
		writeError(w, http.StatusBadRequest, "irreversible_ack_required",
			"selected tool is irreversible; set acknowledge_irreversible=true to approve it")
		return
	}

	now := s.now().UTC()
	approval := &domain.ApprovalRecord{
		ID:                      newID("approval"),
		Approver:                approver,
		Decision:                decision,
		ToolID:                  body.ToolID,
		ToolVersion:             body.ToolVersion,
		Note:                    strings.TrimSpace(body.Note),
		AcknowledgeIrreversible: body.AcknowledgeIrreversible,
		PermissionSnapshot:      append([]string(nil), user.Permissions...),
		CreatedAt:               now,
	}
	plan.Approval = approval
	plan.ApprovalHistory = append(plan.ApprovalHistory, approval)
	if decision == "approved" {
		plan.State = domain.PlanApproved
	} else {
		plan.State = domain.PlanRejected
	}
	plan.UpdatedAt = now
	plan.History = append(plan.History, domain.HistoryEvent{
		At:   now,
		Type: "approval_" + decision,
		Message: fmt.Sprintf("approver %s recorded %s for %s %s",
			approver, decision, approval.ToolID, approval.ToolVersion),
	})
	if err := s.store.SavePlan(plan); err != nil {
		writeError(w, http.StatusInternalServerError, "persist_failed", err.Error())
		return
	}
	auditType := "plan_approved"
	if decision != "approved" {
		auditType = "plan_rejected"
	}
	audit := domain.AuditRecord{
		ID:          newID("audit"),
		At:          now,
		Type:        auditType,
		Actor:       approver,
		PlanID:      plan.ID,
		ToolID:      approval.ToolID,
		ToolVersion: approval.ToolVersion,
		Rationale:   plan.Decision.Rationale,
		Approval:    approval,
		Details: map[string]any{
			"state":                    plan.State,
			"permission_snapshot":      approval.PermissionSnapshot,
			"acknowledge_irreversible": approval.AcknowledgeIrreversible,
		},
	}
	if err := s.store.AppendAudit(audit); err != nil {
		writeError(w, http.StatusInternalServerError, "audit_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func normalizeApprovalDecision(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "approve", "approved", "accept", "accepted":
		return "approved", nil
	case "reject", "rejected", "deny", "denied":
		return "rejected", nil
	case "":
		return "", errors.New("decision is required: approved or rejected")
	default:
		return "", fmt.Errorf("unsupported decision %q", value)
	}
}

func selectedIrreversible(plan *domain.Plan) bool {
	for _, candidate := range plan.Candidates {
		if candidate.ToolID == plan.Decision.SelectedToolID &&
			candidate.ToolVersion == plan.Decision.SelectedToolVersion {
			return candidate.Irreversible
		}
	}
	return false
}
