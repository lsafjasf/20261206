package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"actionaudit/internal/service"
	"actionaudit/internal/store"
)

type Server struct {
	store   *store.Store
	service *service.Service
	mux     *http.ServeMux
}

func NewHandler(st *store.Store, svc *service.Service) http.Handler {
	server := &Server{store: st, service: svc, mux: http.NewServeMux()}
	server.routes()
	return server.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /plans", s.handlePlans)
	s.mux.HandleFunc("GET /plans/{planId}", s.handlePlan)
	s.mux.HandleFunc("GET /runs", s.handleRuns)
	s.mux.HandleFunc("GET /runs/{runNo}", s.handleRun)
	s.mux.HandleFunc("POST /runs/{runNo}/audit", s.handleAuditRun)
	s.mux.HandleFunc("GET /runs/{runNo}/audit", s.handleAudit)
	s.mux.HandleFunc("GET /runs/{runNo}/receipts", s.handleReceipts)
	s.mux.HandleFunc("GET /runs/{runNo}/receipts/{stepId}", s.handleReceipt)
	s.mux.HandleFunc("POST /runs/{runNo}/steps/{stepId}/objections", s.handleStepObjection)
	s.mux.HandleFunc("GET /audits", s.handleAudits)
	s.mux.HandleFunc("GET /audits/summary", s.handleAuditSummary)
	s.mux.HandleFunc("POST /objections", s.handleCreateObjection)
	s.mux.HandleFunc("GET /objections", s.handleObjections)
	s.mux.HandleFunc("POST /objections/{id}/resolve", s.handleResolveObjection)
	s.mux.HandleFunc("GET /scores", s.handleScores)
	s.mux.HandleFunc("GET /scores/{runNo}", s.handleRunScores)
	s.mux.HandleFunc("GET /rules", s.handleRules)
	s.mux.HandleFunc("GET /rules/{id}", s.handleRule)
	s.mux.HandleFunc("POST /rules/{id}/update", s.handleRuleUpdate)
	s.mux.HandleFunc("PUT /rules/{id}", s.handleRuleUpdate)
	s.mux.HandleFunc("GET /mock/verify", s.handleMockVerify)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	defer r.Body.Close()
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": message, "code": code})
}

func runNoFrom(r *http.Request, w http.ResponseWriter) (int, bool) {
	runNo, err := strconv.Atoi(r.PathValue("runNo"))
	if err != nil || runNo <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_run_no", "runNo 必须为正整数")
		return 0, false
	}
	return runNo, true
}
