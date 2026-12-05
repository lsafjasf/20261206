package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"deadlockctl/internal/coordinator"
)

// Server exposes the coordinator over HTTP with versioned JSON responses.
type Server struct {
	Engine *coordinator.Engine
	Store  *coordinator.JSONStore
	Mux    *http.ServeMux
}

func NewServer(engine *coordinator.Engine, store *coordinator.JSONStore) *Server {
	s := &Server{Engine: engine, Store: store, Mux: http.NewServeMux()}
	s.routes()
	return s
}

// Envelope wraps every response with the current state version so callers can
// detect concurrent changes via X-State-Version.
type Envelope struct {
	Version int             `json:"version"`
	Kind    string          `json:"kind"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *APIError       `json:"error,omitempty"`
}

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, kind string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	env := Envelope{Version: s.Engine.Version(), Kind: kind, Data: raw}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-State-Version", strconv.Itoa(env.Version))
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

func (s *Server) writeError(w http.ResponseWriter, status int, code, message string) {
	env := Envelope{
		Version: s.Engine.Version(),
		Kind:    "error",
		Error:   &APIError{Code: code, Message: message},
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-State-Version", strconv.Itoa(env.Version))
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) routes() {
	s.Mux.HandleFunc("GET /healthz", s.handleHealth)
	s.Mux.HandleFunc("GET /api/v1/state", s.handleState)
	s.Mux.HandleFunc("GET /api/v1/snapshots/{version}", s.handleSnapshot)
	s.Mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	s.Mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	s.Mux.HandleFunc("POST /api/v1/tasks/{id}/checkpoints", s.handleCheckpoint)
	s.Mux.HandleFunc("POST /api/v1/tasks/{id}/resume", s.handleResume)
	s.Mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", s.handleCancel)
	s.Mux.HandleFunc("POST /api/v1/tasks/{id}/complete", s.handleComplete)
	s.Mux.HandleFunc("POST /api/v1/tasks/{id}/leases", s.handleAcquire)
	s.Mux.HandleFunc("POST /api/v1/leases/{name}/release", s.handleRelease)
	s.Mux.HandleFunc("GET /api/v1/blocks", s.handleBlocks)
	s.Mux.HandleFunc("GET /api/v1/resolutions", s.handleResolutions)
	s.Mux.HandleFunc("GET /api/v1/deadlocks", s.handleDeadlocks)
	s.Mux.HandleFunc("POST /api/v1/timeouts", s.handleTimeouts)
	s.Mux.HandleFunc("POST /api/v1/expirations", s.handleExpirations)
}
