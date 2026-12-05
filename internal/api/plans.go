package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"toolplan/internal/domain"
	"toolplan/internal/planner"
)

type replayResponse struct {
	PlanID       string                 `json:"plan_id"`
	ReplaySHA256 string                 `json:"replay_sha256"`
	Source       string                 `json:"source"`
	State        string                 `json:"state"`
	Candidates   []domain.Candidate     `json:"candidates"`
	Comparisons  []domain.Comparison    `json:"comparisons"`
	Decision     domain.Decision        `json:"decision"`
	Approval     *domain.ApprovalRecord `json:"approval,omitempty"`
	Plan         *domain.Plan           `json:"plan"`
}

func (s *Server) createPlan(w http.ResponseWriter, request *http.Request) {
	var body domain.PlanRequest
	if err := decodeJSON(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := planner.ValidateRequest(body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_plan_request", err.Error())
		return
	}

	actor := s.actor(request, body.Actor)
	body.Actor = actor
	user, ok := s.mock.User(actor)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown_actor", fmt.Sprintf("actor %q is not in the local mock user registry", actor))
		return
	}

	now := s.now().UTC()
	result := planner.Plan(planner.Input{
		Request:     body,
		Actor:       actor,
		Permissions: user.Permissions,
		Tools:       s.mock.Tools(),
	})
	plan := &domain.Plan{
		ID:                 newID("plan"),
		State:              domain.PlanPendingConfirmation,
		CreatedAt:          now,
		UpdatedAt:          now,
		Request:            body,
		Actor:              actor,
		PermissionSnapshot: append([]string(nil), user.Permissions...),
		Candidates:         result.Candidates,
		Comparisons:        result.Comparisons,
		Decision:           result.Decision,
		History: []domain.HistoryEvent{{
			At:      now,
			Type:    "planned",
			Message: "Candidates compared and a pending-confirmation decision was recorded.",
		}},
	}
	if err := s.store.SavePlan(plan); err != nil {
		writeError(w, http.StatusInternalServerError, "persist_failed", err.Error())
		return
	}
	audit := domain.AuditRecord{
		ID:          newID("audit"),
		At:          now,
		Type:        "plan_created",
		Actor:       actor,
		PlanID:      plan.ID,
		ToolID:      plan.Decision.SelectedToolID,
		ToolVersion: plan.Decision.SelectedToolVersion,
		Rationale:   plan.Decision.Rationale,
		Details: map[string]any{
			"state":       plan.State,
			"candidates":  len(plan.Candidates),
			"comparisons": len(plan.Comparisons),
			"permissions": plan.PermissionSnapshot,
			"plan_file":   plan.PlanFile,
		},
	}
	if err := s.store.AppendAudit(audit); err != nil {
		writeError(w, http.StatusInternalServerError, "audit_failed", err.Error())
		return
	}
	w.Header().Set("Location", "/api/v1/plans/"+plan.ID)
	writeJSON(w, http.StatusCreated, plan)
}

func (s *Server) getPlan(w http.ResponseWriter, request *http.Request) {
	plan, err := s.store.LoadPlan(request.PathValue("id"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "plan_not_found", "plan does not exist")
			return
		}
		writeError(w, http.StatusBadRequest, "load_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) replayPlan(w http.ResponseWriter, request *http.Request) {
	plan, err := s.store.LoadPlan(request.PathValue("id"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "plan_not_found", "plan does not exist")
			return
		}
		writeError(w, http.StatusBadRequest, "load_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, replayResponse{
		PlanID:       plan.ID,
		ReplaySHA256: plan.ReplaySHA256,
		Source:       plan.PlanFile,
		State:        plan.State,
		Candidates:   plan.Candidates,
		Comparisons:  plan.Comparisons,
		Decision:     plan.Decision,
		Approval:     plan.Approval,
		Plan:         plan,
	})
}
