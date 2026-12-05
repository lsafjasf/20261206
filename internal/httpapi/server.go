package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"retrievalplan/internal/mock"
	"retrievalplan/internal/plan"
)

type Server struct {
	mux     *http.ServeMux
	service *plan.Service
	mock    *mock.Provider
	logger  *log.Logger
}

func New(service *plan.Service, provider *mock.Provider, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	server := &Server{
		mux:     http.NewServeMux(),
		service: service,
		mock:    provider,
		logger:  logger,
	}
	server.routes()
	return server
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1", s.handleServiceInfo)

	s.mux.HandleFunc("GET /api/v1/plans", s.handleListPlans)
	s.mux.HandleFunc("POST /api/v1/plans", s.handleCreatePlan)
	s.mux.HandleFunc("GET /api/v1/plans/{id}", s.handleGetPlan)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/candidates", s.handleCandidates)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/versions", s.handleListVersions)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/versions/{version}", s.handleGetVersion)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/versions/{version}/preview", s.handleGetVersion)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/versions/{version}/confirm", s.handleConfirm)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/versions/{version}/select", s.handleSelect)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/versions/{version}/execute", s.handleExecute)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/versions/{version}/recall", s.handleRecall)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/versions/{version}/cache", s.handleVersionCache)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/compare", s.handleCompare)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/versions/{version}/compare/{right}", s.handleComparePath)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/rollback", s.handleRollback)

	s.mux.HandleFunc("GET /api/v1/mock/stats", s.handleMockStats)
	s.mux.HandleFunc("GET /api/v1/mock/records", s.handleMockRecords)
	s.mux.HandleFunc("GET /api/v1/failures", s.handleFailures)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"dataset_version": s.mock.DatasetVersion(),
	})
}

func (s *Server) handleServiceInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "retrieval-plan-control",
		"version": "v1",
		"constraints": []string{
			"broad filters require version-scoped confirmation before execution",
			"execution caches are bound to plan version and filter hash",
			"selection rationale, experiment snapshots, and rollback points are stored as JSON",
			"mock recall reports full diff counts and record-level failures",
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	payload := map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	}
	if details != nil {
		payload["error"].(map[string]any)["details"] = details
	}
	writeJSON(w, status, payload)
}

func (s *Server) writeServiceError(w http.ResponseWriter, err error) {
	var gate *plan.GateError
	switch {
	case errors.As(err, &gate):
		writeError(w, http.StatusConflict, "unconfirmed_broad_conditions", gate.Error(), map[string]any{
			"missing": gate.Missing,
		})
	case errors.Is(err, plan.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), nil)
	case errors.Is(err, plan.ErrPlanExists):
		writeError(w, http.StatusConflict, "plan_exists", err.Error(), nil)
	case errors.Is(err, plan.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error(), nil)
	case errors.Is(err, plan.ErrNotExecutable):
		writeError(w, http.StatusConflict, "not_executable", err.Error(), nil)
	default:
		s.logger.Printf("request failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	defer r.Body.Close()
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("request body must contain one JSON object")
	}
	return nil
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return decodeJSON(w, r, destination)
}

func parseVersion(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := strings.TrimSpace(r.PathValue("version"))
	version, err := strconv.Atoi(raw)
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "invalid_version", "version must be a positive integer", nil)
		return 0, false
	}
	return version, true
}
