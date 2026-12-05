package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/plan"
)

func (s *Server) handleListPlans(w http.ResponseWriter, _ *http.Request) {
	plans, err := s.service.ListPlans()
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var request plan.CreatePlanRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.CreatePlan(r.Context(), request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	meta, err := s.service.GetPlan(r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handleCandidates(w http.ResponseWriter, r *http.Request) {
	var request plan.CandidateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.GenerateCandidates(r.Context(), r.PathValue("id"), request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	versions, err := s.service.ListVersions(r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	result, err := s.service.GetVersion(r.PathValue("id"), version)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	var request plan.ConfirmRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.Confirm(r.Context(), r.PathValue("id"), version, request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	var request plan.SelectRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.Select(r.Context(), r.PathValue("id"), version, request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	var request plan.ExecuteRequest
	if err := decodeOptionalJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.Execute(r.Context(), r.PathValue("id"), version, request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRecall(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	var request plan.ExecuteRequest
	if err := decodeOptionalJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	request.IncludeRecords = true
	result, err := s.service.Execute(r.Context(), r.PathValue("id"), version, request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var request plan.RollbackRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	result, err := s.service.Rollback(r.Context(), r.PathValue("id"), request)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	left, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("left")))
	if err != nil || left < 1 {
		writeError(w, http.StatusBadRequest, "invalid_version", "left must be a positive integer", nil)
		return
	}
	right, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("right")))
	if err != nil || right < 1 {
		writeError(w, http.StatusBadRequest, "invalid_version", "right must be a positive integer", nil)
		return
	}
	result, err := s.service.Compare(r.PathValue("id"), left, right)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleComparePath(w http.ResponseWriter, r *http.Request) {
	left, ok := parseVersion(w, r)
	if !ok {
		return
	}
	rightRaw := strings.TrimSpace(r.PathValue("right"))
	right, err := strconv.Atoi(rightRaw)
	if err != nil || right < 1 {
		writeError(w, http.StatusBadRequest, "invalid_version", "right must be a positive integer", nil)
		return
	}
	result, err := s.service.Compare(r.PathValue("id"), left, right)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleVersionCache(w http.ResponseWriter, r *http.Request) {
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	entries, err := s.service.Caches(r.PathValue("id"))
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	filtered := make([]domain.CacheEnvelope, 0)
	for _, entry := range entries {
		if entry.PlanVersion == version {
			filtered = append(filtered, entry)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": version,
		"entries": filtered,
		"count":   len(filtered),
	})
}

func (s *Server) handleMockStats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mock.Stats())
}

func (s *Server) handleMockRecords(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 10000 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 10000", nil)
			return
		}
		limit = parsed
	}
	records := s.mock.SampleRecords(limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset_version": s.mock.DatasetVersion(),
		"records":         records,
	})
}

func (s *Server) handleFailures(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be positive", nil)
			return
		}
		limit = parsed
	}
	entries, err := s.service.Failures(limit)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"failure_log_path": "failures.json",
		"entries":          entries,
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, indexHTML)
}
