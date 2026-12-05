// Package httpapi exposes the obligation engine over a JSON HTTP API using
// only the standard library.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"contractobligations/internal/domain"
	"contractobligations/internal/engine"
)

type Server struct {
	engine *engine.Engine
	mux    *http.ServeMux
}

func New(eng *engine.Engine) *Server {
	s := &Server{engine: eng, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, engine.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, engine.ErrConflict), errors.Is(err, engine.ErrDuplicateID),
		errors.Is(err, engine.ErrClauseInUse):
		status = http.StatusConflict
	case errors.Is(err, engine.ErrValidation), errors.Is(err, engine.ErrDanglingRef):
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	m.HandleFunc("POST /api/contracts", s.createContract)
	m.HandleFunc("GET /api/contracts", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.Contracts())
	})

	m.HandleFunc("POST /api/clauses", s.addClause)
	m.HandleFunc("GET /api/clauses", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.Clauses(r.URL.Query().Get("contractId")))
	})
	m.HandleFunc("PUT /api/clauses/{id}", s.updateClause)
	m.HandleFunc("DELETE /api/clauses/{id}", s.deleteClause)

	m.HandleFunc("GET /api/obligations", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.Obligations(r.URL.Query().Get("contractId")))
	})
	m.HandleFunc("GET /api/obligations/{id}", s.getObligation)
	m.HandleFunc("GET /api/conflicts", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.Conflicts())
	})
	m.HandleFunc("GET /api/cycles", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.CurrentCycles())
	})

	m.HandleFunc("GET /api/extract", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.ExtractionBatch(r.URL.Query().Get("contractId")))
	})
	m.HandleFunc("GET /api/extract/{id}", s.extractOne)

	m.HandleFunc("POST /api/clauses/{id}/interpretations", s.addInterpretation)
	m.HandleFunc("GET /api/interpretations", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.Interpretations(r.URL.Query().Get("clauseId")))
	})

	m.HandleFunc("POST /api/snapshots", s.createSnapshot)
	m.HandleFunc("GET /api/snapshots", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.ListSnapshots())
	})
	m.HandleFunc("POST /api/snapshots/{id}/rollback", s.rollback)
}

func (s *Server) createContract(w http.ResponseWriter, r *http.Request) {
	var c domain.Contract
	if err := decode(r, &c); err != nil {
		writeError(w, fmt.Errorf("%w: invalid JSON body: %s", engine.ErrValidation, err.Error()))
		return
	}
	created, err := s.engine.CreateContract(c)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) addClause(w http.ResponseWriter, r *http.Request) {
	var in engine.ClauseInput
	if err := decode(r, &in); err != nil {
		writeError(w, fmt.Errorf("%w: invalid JSON body: %s", engine.ErrValidation, err.Error()))
		return
	}
	clause, result, err := s.engine.AddClause(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"clause": clause, "recompute": result})
}

func (s *Server) updateClause(w http.ResponseWriter, r *http.Request) {
	var in engine.ClauseInput
	if err := decode(r, &in); err != nil {
		writeError(w, fmt.Errorf("%w: invalid JSON body: %s", engine.ErrValidation, err.Error()))
		return
	}
	clause, result, err := s.engine.UpdateClause(r.PathValue("id"), in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clause": clause, "recompute": result})
}

func (s *Server) deleteClause(w http.ResponseWriter, r *http.Request) {
	result, err := s.engine.DeleteClause(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": r.PathValue("id"), "recompute": result})
}

func (s *Server) getObligation(w http.ResponseWriter, r *http.Request) {
	view, err := s.engine.ObligationView(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) extractOne(w http.ResponseWriter, r *http.Request) {
	report, err := s.engine.ExtractionReport(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

type interpretationRequest struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

func (s *Server) addInterpretation(w http.ResponseWriter, r *http.Request) {
	var req interpretationRequest
	if err := decode(r, &req); err != nil {
		writeError(w, fmt.Errorf("%w: invalid JSON body: %s", engine.ErrValidation, err.Error()))
		return
	}
	interp, err := s.engine.AddInterpretation(r.PathValue("id"), strings.TrimSpace(req.Author), strings.TrimSpace(req.Text))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, interp)
}

type snapshotRequest struct {
	Label string `json:"label"`
}

func (s *Server) createSnapshot(w http.ResponseWriter, r *http.Request) {
	var req snapshotRequest
	if err := decode(r, &req); err != nil {
		writeError(w, fmt.Errorf("%w: invalid JSON body: %s", engine.ErrValidation, err.Error()))
		return
	}
	meta, err := s.engine.CreateSnapshot(req.Label)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	safety, result, err := s.engine.Rollback(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"safetySnapshot": safety, "recompute": result})
}
