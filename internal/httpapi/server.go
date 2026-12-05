// Package httpapi exposes the guard engine and local mock over net/http.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/guard"
	"runtimeguard/internal/mock"
)

// Server wires HTTP handlers to an engine and its local provider.
type Server struct {
	engine *guard.Engine
	mock   *mock.Provider
	logger *slog.Logger
}

// New creates the HTTP API. A nil logger is replaced with a quiet logger.
func New(engine *guard.Engine, provider *mock.Provider, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{engine: engine, mock: provider, logger: logger}
}

// Handler returns the complete route table. Go 1.22+ method patterns make
// read and write authorization explicit at the routing layer.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/snapshot", s.snapshot)
	mux.HandleFunc("GET /api/capabilities", s.capabilities)
	mux.HandleFunc("GET /api/changes", s.changes)
	mux.HandleFunc("POST /api/changes/{id}/approve", s.approveChange)
	mux.HandleFunc("GET /api/plans", s.plans)
	mux.HandleFunc("POST /api/plans", s.createPlan)
	mux.HandleFunc("GET /api/plans/{id}", s.plan)
	mux.HandleFunc("POST /api/plans/{id}/steps/{stepID}/execute", s.executeStep)
	mux.HandleFunc("GET /api/batches", s.batches)
	mux.HandleFunc("GET /api/batches/{id}", s.batch)
	mux.HandleFunc("GET /api/failures", s.failures)
	mux.HandleFunc("POST /api/scan", s.scan)

	mux.HandleFunc("GET /mock/capabilities", s.mockCapabilities)
	mux.HandleFunc("POST /mock/capabilities/add", s.mockAdd)
	mux.HandleFunc("POST /mock/capabilities/update", s.mockUpdate)
	mux.HandleFunc("POST /mock/capabilities/remove", s.mockRemove)
	mux.HandleFunc("POST /mock/capabilities/delay", s.mockDelay)
	mux.HandleFunc("POST /mock/invoke", s.mockInvoke)
	mux.HandleFunc("GET /mock/calls", s.mockCalls)
	return s.requestLog(mux)
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		s.logger.Info("http request", "method", r.Method, "path", r.URL.Path,
			"elapsed", time.Since(start).String())
	})
}

type errorBody struct {
	Code      string           `json:"code"`
	Message   string           `json:"message"`
	WriteGate domain.WriteGate `json:"write_gate,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, guard.ErrWritePaused):
		status, code = http.StatusPreconditionRequired, "write_paused"
	case errors.Is(err, guard.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, guard.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, guard.ErrInvalidRequest):
		status, code = http.StatusBadRequest, "invalid_request"
	default:
		var unavailable *guard.UnavailableError
		if errors.As(err, &unavailable) {
			status, code = http.StatusUnprocessableEntity, "capability_unavailable"
		}
	}
	body := errorBody{Code: code, Message: err.Error()}
	if code == "write_paused" {
		body.WriteGate = s.engine.Gate()
	}
	writeJSON(w, status, errorResponse{Error: body})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}
