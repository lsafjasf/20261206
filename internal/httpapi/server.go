// Package httpapi exposes the rewrite guard service over net/http.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/service"
)

// Server wires HTTP handlers to the rewrite service.
type Server struct {
	service *service.Service
	logger  *slog.Logger
}

// New creates the HTTP API.
func New(svc *service.Service, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{service: svc, logger: logger}
}

// Handler returns all routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /mock/queries", s.mockQueries)
	mux.HandleFunc("GET /mock/queries/{id}", s.mockQuery)

	mux.HandleFunc("GET /api/snapshots", s.snapshots)
	mux.HandleFunc("POST /api/snapshots", s.createSnapshot)
	mux.HandleFunc("GET /api/snapshots/{id}", s.snapshot)
	mux.HandleFunc("POST /api/snapshots/{id}/query", s.querySnapshot)
	mux.HandleFunc("GET /api/snapshots/{id}/query", s.recallSnapshot)
	mux.HandleFunc("POST /api/snapshots/{id}/selections", s.selectRewrite)

	mux.HandleFunc("POST /api/query", s.queryByBody)
	mux.HandleFunc("GET /api/query/{id}", s.recallSnapshot)
	mux.HandleFunc("GET /api/archive", s.archive)
	mux.HandleFunc("GET /api/archive/verify", s.verifyArchive)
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
	Code          string                `json:"code"`
	Message       string                `json:"message"`
	Invalidations []domain.Invalidation `json:"invalidations,omitempty"`
	Checks        []string              `json:"checks,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	body := errorBody{Message: err.Error()}
	var stopped *service.StoppedError
	var validation *service.ValidationError
	switch {
	case errors.As(err, &stopped):
		status, code = http.StatusConflict, "execution_stopped"
		body.Invalidations = stopped.Invalidations
	case errors.As(err, &validation):
		status, code = http.StatusUnprocessableEntity, "validation_failed"
		body.Checks = validation.Errors
	case errors.Is(err, service.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, service.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, service.ErrInvalidRequest):
		status, code = http.StatusBadRequest, "invalid_request"
	}
	body.Code, body.Message = code, err.Error()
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
