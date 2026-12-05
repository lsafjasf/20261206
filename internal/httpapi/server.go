// Package httpapi exposes the experiment engine over HTTP using only the
// standard library. Go 1.22+ method-aware routing patterns are used.
package httpapi

import (
	"encoding/json"
	"net/http"

	"abquality/internal/experiment"
)

// Server wires the engine to HTTP handlers.
type Server struct {
	engine *experiment.Engine
	mux    *http.ServeMux
}

func New(engine *experiment.Engine) *Server {
	s := &Server{engine: engine, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.health)
	s.mux.HandleFunc("POST /v1/experiments", s.createExperiment)
	s.mux.HandleFunc("GET /v1/experiments", s.listExperiments)
	s.mux.HandleFunc("GET /v1/experiments/{id}", s.getExperiment)
	s.mux.HandleFunc("POST /v1/experiments/{id}/ingest", s.ingest)
	s.mux.HandleFunc("POST /v1/experiments/{id}/evaluate", s.evaluate)
	s.mux.HandleFunc("POST /v1/experiments/{id}/stop", s.stop)
	s.mux.HandleFunc("POST /v1/experiments/{id}/rollback", s.rollback)
	s.mux.HandleFunc("GET /v1/experiments/{id}/receipts", s.receipts)
	s.mux.HandleFunc("GET /v1/experiments/{id}/failures", s.failures)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
