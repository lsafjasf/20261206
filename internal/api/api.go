// Package api exposes the versioned HTTP interface for the service.
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"reviewd/internal/engine"
	"reviewd/internal/lease"
	"reviewd/internal/mock"
	"reviewd/internal/model"
	"reviewd/internal/store"
)

// Server wires the engine, lease manager, and store into HTTP handlers.
type Server struct {
	engine *engine.Engine
	leases *lease.Manager
	store  *store.Store
}

// New builds a Server and its /v1 mux.
func New(e *engine.Engine, lm *lease.Manager, st *store.Store) *Server {
	return &Server{engine: e, leases: lm, store: st}
}

// Mux returns the versioned router. All routes live under /v1.
func (s *Server) Mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/rules", s.listRules)
	mux.HandleFunc("POST /v1/rules", s.createRule)
	mux.HandleFunc("POST /v1/rules/{id}/update", s.updateRule)
	mux.HandleFunc("POST /v1/rules/{id}/rerun", s.rerunRule)
	mux.HandleFunc("GET /v1/conflicts", s.listConflicts)
	mux.HandleFunc("GET /v1/conflicts/{id}", s.getConflict)
	mux.HandleFunc("POST /v1/adjudications", s.adjudicate)
	mux.HandleFunc("GET /v1/thresholds", s.listThresholds)
	mux.HandleFunc("GET /v1/samples", s.listSamples)
	mux.HandleFunc("POST /v1/samples", s.createSample)
	mux.HandleFunc("GET /v1/samples/{id}", s.getSample)
	mux.HandleFunc("POST /v1/samples/{id}/evaluate", s.evaluateSample)
	mux.HandleFunc("GET /v1/leases", s.listLeases)
	mux.HandleFunc("POST /v1/leases", s.acquireLease)
	mux.HandleFunc("POST /v1/leases/{id}/release", s.releaseLease)
	mux.HandleFunc("POST /v1/mock/run", s.runMock)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, engine.ErrRuleNotFound),
		errors.Is(err, engine.ErrSampleNotFound),
		errors.Is(err, engine.ErrConflictNotFound),
		errors.Is(err, lease.ErrLeaseNotFound):
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return false
	}
	return true
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.Rules())
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	var rule model.Rule
	if !decode(w, r, &rule) {
		return
	}
	writeJSON(w, http.StatusCreated, s.engine.RegisterRule(rule))
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	var next model.Rule
	if !decode(w, r, &next) {
		return
	}
	rule, err := s.engine.UpdateRule(r.PathValue("id"), next)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) rerunRule(w http.ResponseWriter, r *http.Request) {
	judgments, err := s.engine.Rerun(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"judgments": judgments})
}

// listConflicts locates conflicting fragments, optionally narrowed to a
// rule version via ?ruleId=...&version=....
func (s *Server) listConflicts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	version := 0
	if raw := q.Get("version"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid version"})
			return
		}
		version = n
	}
	writeJSON(w, http.StatusOK, s.engine.Conflicts(q.Get("ruleId"), version))
}

// getConflict presents evidence and affected samples side by side.
func (s *Server) getConflict(w http.ResponseWriter, r *http.Request) {
	view, err := s.engine.ConflictView(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) adjudicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConflictID string      `json:"conflictId"`
		FinalLevel model.Level `json:"finalLevel"`
		Note       string      `json:"note"`
		DecidedBy  string      `json:"decidedBy"`
	}
	if !decode(w, r, &body) {
		return
	}
	a, err := s.engine.Adjudicate(body.ConflictID, body.DecidedBy, body.FinalLevel, body.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) listThresholds(w http.ResponseWriter, r *http.Request) {
	records, err := s.store.Thresholds()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (s *Server) listSamples(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.Samples())
}

func (s *Server) createSample(w http.ResponseWriter, r *http.Request) {
	var sample model.Sample
	if !decode(w, r, &sample) {
		return
	}
	s.engine.AddSample(sample)
	writeJSON(w, http.StatusCreated, sample)
}

func (s *Server) getSample(w http.ResponseWriter, r *http.Request) {
	sample, err := s.engine.Sample(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

func (s *Server) evaluateSample(w http.ResponseWriter, r *http.Request) {
	judgments, err := s.engine.Evaluate(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"judgments": judgments})
}

func (s *Server) listLeases(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.leases.Reconcile())
}

func (s *Server) acquireLease(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Resource string `json:"resource"`
		Holder   string `json:"holder"`
		TTLSecs  int64  `json:"ttlSeconds"`
	}
	if !decode(w, r, &body) {
		return
	}
	l := s.leases.Acquire(body.ID, body.Resource, body.Holder, time.Duration(body.TTLSecs)*time.Second)
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) releaseLease(w http.ResponseWriter, r *http.Request) {
	if err := s.leases.Release(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "released"})
}

func (s *Server) runMock(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, mock.Run(s.engine, s.leases))
}
