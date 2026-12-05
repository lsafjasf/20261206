// Package api exposes the terminology service over HTTP using only the
// Go 1.24 standard library.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"termsvc/internal/dictionary"
	"termsvc/internal/recall"
	"termsvc/internal/regional"
	"termsvc/internal/store"
)

// Server wires the service layers to HTTP handlers.
type Server struct {
	Store    *store.Store
	Dict     *dictionary.Service
	Registry *recall.Registry
	Engine   *recall.Engine
	Regions  *regional.Provider
	Mux      *http.ServeMux
	Logger   *log.Logger
}

// NewServer constructs the routing tree.
func NewServer(st *store.Store, dict *dictionary.Service, reg *recall.Registry,
	engine *recall.Engine, regions *regional.Provider, logger *log.Logger) *Server {

	s := &Server{
		Store:    st,
		Dict:     dict,
		Registry: reg,
		Engine:   engine,
		Regions:  regions,
		Mux:      http.NewServeMux(),
		Logger:   logger,
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.Mux.HandleFunc("GET /healthz", s.health)

	s.Mux.HandleFunc("POST /api/mappings", s.initMapping)
	s.Mux.HandleFunc("GET /api/mappings", s.listMappings)
	s.Mux.HandleFunc("GET /api/mappings/{lp}/{domain}", s.getMapping)
	s.Mux.HandleFunc("POST /api/mappings/{lp}/{domain}/submit", s.submit)
	s.Mux.HandleFunc("POST /api/mappings/{lp}/{domain}/approve", s.approve)
	s.Mux.HandleFunc("GET /api/mappings/{lp}/{domain}/conflicts", s.conflicts)
	s.Mux.HandleFunc("POST /api/mappings/{lp}/{domain}/conflicts/{id}/resolve", s.resolveConflict)
	s.Mux.HandleFunc("GET /api/mappings/{lp}/{domain}/versions", s.listVersions)
	s.Mux.HandleFunc("GET /api/mappings/{lp}/{domain}/versions/{version}", s.getVersion)
	s.Mux.HandleFunc("POST /api/mappings/{lp}/{domain}/rollback/{version}", s.rollback)

	s.Mux.HandleFunc("POST /api/queries", s.registerQuery)
	s.Mux.HandleFunc("GET /api/queries", s.listQueries)
	s.Mux.HandleFunc("GET /api/queries/{id}", s.getQuery)
	s.Mux.HandleFunc("POST /api/recall", s.recall)

	s.Mux.HandleFunc("GET /api/audits", s.audits)
	s.Mux.HandleFunc("GET /api/paragraphs", s.listParagraphs)
	s.Mux.HandleFunc("POST /api/paragraphs", s.addParagraph)
	s.Mux.HandleFunc("GET /api/regional", s.regionalEntries)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dictionary.ErrMappingNotFound), errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, dictionary.ErrLowConfidence),
		errors.Is(err, dictionary.ErrAlreadyLocked),
		errors.Is(err, dictionary.ErrNoCandidates),
		errors.Is(err, dictionary.ErrTermNotFound):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
}
