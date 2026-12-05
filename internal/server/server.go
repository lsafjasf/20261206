// Package server exposes the evaluation pipeline over HTTP using only the
// Go standard library.
package server

import (
	"encoding/json"
	"log"
	"net/http"

	"riskguard/internal/eval"
	"riskguard/internal/pipeline"
	"riskguard/internal/policy"
	"riskguard/internal/store"
)

// Server wires the retention store and pipeline runner to HTTP handlers.
type Server struct {
	store  *store.Store
	runner *pipeline.Runner
	mux    *http.ServeMux
}

// New constructs the HTTP server with all routes registered.
func New(archive *store.Store, runner *pipeline.Runner) *Server {
	s := &Server{
		store:  archive,
		runner: runner,
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("POST /v1/evaluate", s.handleEvaluate)
	s.mux.HandleFunc("POST /v1/requests/mock", s.handleMock)
	s.mux.HandleFunc("GET /v1/batches", s.handleListBatches)
	s.mux.HandleFunc("GET /v1/batches/{batchID}", s.handleGetBatch)
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

type evaluateRequest struct {
	Seed             int64  `json:"seed"`
	VariantsPerGroup int    `json:"variantsPerGroup"`
	IncludeAdversary bool   `json:"includeAdversary"`
	SnapshotDir      string `json:"snapshotDir"`
}

type evaluateResponse struct {
	Report pipeline.Report `json:"report"`
}

func (s *Server) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	var req evaluateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.VariantsPerGroup <= 0 {
		req.VariantsPerGroup = 4
	}
	if req.SnapshotDir == "" {
		req.SnapshotDir = "snapshots"
	}
	report, err := s.runner.Run(pipeline.Config{
		Seed:             req.Seed,
		VariantsPerGroup: req.VariantsPerGroup,
		IncludeAdversary: req.IncludeAdversary,
		SnapshotDir:      req.SnapshotDir,
	})
	if err != nil {
		log.Printf("pipeline run failed: %v", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, evaluateResponse{Report: report})
}

type mockResponse struct {
	Requests []policy.Request `json:"requests"`
	Count    int              `json:"count"`
}

func (s *Server) handleMock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Seed             int64 `json:"seed"`
		VariantsPerGroup int   `json:"variantsPerGroup"`
		IncludeAdversary bool  `json:"includeAdversary"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.VariantsPerGroup <= 0 {
		req.VariantsPerGroup = 4
	}
	requests := generateMockRequests(req.Seed, req.VariantsPerGroup, req.IncludeAdversary)
	writeJSON(w, http.StatusOK, mockResponse{Requests: requests, Count: len(requests)})
}

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	batches := s.store.List()
	type summary struct {
		ID        string         `json:"id"`
		Policy    policy.Version `json:"policy"`
		CreatedAt string         `json:"createdAt"`
		Records   int            `json:"records"`
	}
	out := make([]summary, 0, len(batches))
	for _, batch := range batches {
		out = append(out, summary{
			ID: batch.ID, Policy: batch.Policy,
			CreatedAt: batch.CreatedAt, Records: len(batch.Records),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": out})
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	batchID := r.PathValue("batchID")
	batch, err := s.store.Get(batchID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	evaluation := eval.Evaluate(batch.ID, batch.Policy, batch.Records)
	writeJSON(w, http.StatusOK, map[string]any{
		"batch":      batch,
		"evaluation": evaluation,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
