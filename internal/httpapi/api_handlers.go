package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/guard"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "service": "runtimeguard",
	})
}

func (s *Server) snapshot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.CapabilityView().Baseline)
}

func (s *Server) capabilities(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.CapabilityView())
}

func (s *Server) changes(w http.ResponseWriter, _ *http.Request) {
	view := s.engine.CapabilityView()
	writeJSON(w, http.StatusOK, map[string]any{
		"changes": view.Changes, "write_gate": view.WriteGate,
		"baseline_digest": view.Baseline.Digest, "compared_at": view.ComparedAt,
	})
}

type recheckSummary struct {
	PlanID  string   `json:"plan_id"`
	StepIDs []string `json:"step_ids"`
}

type plansResponse struct {
	Plans          []domain.Plan    `json:"plans"`
	Changes        []domain.Change  `json:"changes"`
	WriteGate      domain.WriteGate `json:"write_gate"`
	Reconfirmation []recheckSummary `json:"needs_reconfirmation,omitempty"`
}

func (s *Server) plans(w http.ResponseWriter, _ *http.Request) {
	plans := s.engine.Plans()
	rechecks := make([]recheckSummary, 0)
	for _, plan := range plans {
		if ids := plan.ReconfirmationStepIDs(); len(ids) > 0 {
			rechecks = append(rechecks, recheckSummary{PlanID: plan.ID, StepIDs: ids})
		}
	}
	writeJSON(w, http.StatusOK, plansResponse{
		Plans: plans, Changes: s.engine.Changes(),
		WriteGate: s.engine.Gate(), Reconfirmation: rechecks,
	})
}

func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	plan, err := s.engine.Plan(id)
	if err != nil {
		s.writeError(w, guard.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plan": plan, "changes": s.engine.Changes(), "write_gate": s.engine.Gate(),
	})
}

type createPlanRequest struct {
	Caller string        `json:"caller"`
	Name   string        `json:"name"`
	Steps  []domain.Step `json:"steps"`
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	var req createPlanRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	plan, err := s.engine.CreatePlan(req.Caller, req.Name, req.Steps)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

type executeRequest struct {
	Caller string `json:"caller"`
}

func (s *Server) executeStep(w http.ResponseWriter, r *http.Request) {
	var req executeRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	planID := strings.TrimSpace(r.PathValue("id"))
	stepID := strings.TrimSpace(r.PathValue("stepID"))
	result, err := s.engine.ExecuteStep(planID, stepID, req.Caller)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type approveRequest struct {
	Caller string `json:"caller"`
	Note   string `json:"note"`
}

func (s *Server) approveChange(w http.ResponseWriter, r *http.Request) {
	var req approveRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	change, batch, err := s.engine.ApproveChange(
		strings.TrimSpace(r.PathValue("id")), req.Caller, req.Note)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"change": change, "batch": batch, "write_gate": s.engine.Gate(),
	})
}

func (s *Server) batches(w http.ResponseWriter, _ *http.Request) {
	batches, err := s.engine.Batches()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": batches})
}

func (s *Server) batch(w http.ResponseWriter, r *http.Request) {
	batch, err := s.engine.Batch(strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (s *Server) failures(w http.ResponseWriter, r *http.Request) {
	failures, err := s.engine.Failures(strings.TrimSpace(r.URL.Query().Get("caller")))
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"failures": failures})
}

func (s *Server) scan(w http.ResponseWriter, _ *http.Request) {
	report, err := s.engine.Scan()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func wrapInvalid(err error) error {
	return errors.Join(guard.ErrInvalidRequest, err)
}
