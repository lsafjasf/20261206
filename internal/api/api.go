// Package api exposes the boundary-sample service over HTTP using only
// the Go standard library.
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"boundarysvc/internal/mock"
	"boundarysvc/internal/model"
	"boundarysvc/internal/store"
)

// Server wires the store and the local mock into HTTP handlers.
type Server struct {
	st   *store.Store
	mock *mock.Generator
	mux  *http.ServeMux
}

func New(st *store.Store) *Server {
	s := &Server{st: st, mock: mock.New(st), mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /patterns", s.addPattern)
	s.mux.HandleFunc("POST /evidence", s.addEvidence)
	s.mux.HandleFunc("POST /mock/perturb", s.perturb)
	s.mux.HandleFunc("POST /candidates/generate", s.generate)
	s.mux.HandleFunc("GET /candidates", s.listCandidates)
	s.mux.HandleFunc("POST /candidates/{id}/submit", s.submit)
	s.mux.HandleFunc("POST /candidates/{id}/review", s.review)
	s.mux.HandleFunc("GET /archive/{version}", s.archive)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, store.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, store.ErrMissingSource),
		errors.Is(err, store.ErrBadStage),
		errors.Is(err, mock.ErrRetiredEvidence):
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func (s *Server) addPattern(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decode(r, &req); err != nil || req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	p, err := s.st.AddPattern(req.Name, req.Description)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) addEvidence(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PatternID string `json:"pattern_id"`
		Input     string `json:"input"`
		Source    string `json:"source"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	e, err := s.st.AddEvidence(req.PatternID, req.Input, req.Source)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

// perturb runs the local mock. The mock verifies current state and
// generates unvalidated perturbations only.
func (s *Server) perturb(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EvidenceID string `json:"evidence_id"`
	}
	if err := decode(r, &req); err != nil || req.EvidenceID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "evidence_id is required"})
		return
	}
	vars, err := s.mock.Perturb(req.EvidenceID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"variants": vars,
		"note":     "mock output is unvalidated; truth is decided by review, not by the mock",
	})
}

// generate composes a candidate from pattern + evidence + variant and
// archives the generation rationale under the current version.
func (s *Server) generate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PatternID  string `json:"pattern_id"`
		EvidenceID string `json:"evidence_id"`
		VariantID  string `json:"variant_id"`
		Rationale  string `json:"rationale"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	c, created, err := s.st.AddCandidate(req.PatternID, req.EvidenceID, req.VariantID, req.Rationale)
	if err != nil {
		writeErr(w, err)
		return
	}
	code := http.StatusCreated
	if !created {
		code = http.StatusOK // duplicate content merged into existing candidate
	}
	writeJSON(w, code, map[string]any{"candidate": c, "created": created})
}

func (s *Server) listCandidates(w http.ResponseWriter, r *http.Request) {
	stage := model.Stage(r.URL.Query().Get("stage"))
	writeJSON(w, http.StatusOK, s.st.ListCandidates(stage))
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.Submit(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action   string `json:"action"`
		Reason   string `json:"reason"`
		Reviewer string `json:"reviewer"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	c, err := s.st.Review(r.PathValue("id"), req.Action, req.Reason, req.Reviewer)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) archive(w http.ResponseWriter, r *http.Request) {
	v, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "version must be an integer"})
		return
	}
	entries, err := s.st.Archive(v)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}
