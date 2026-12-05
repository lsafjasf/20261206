// Package httpapi exposes the deprecation call-site service using only the
// Go standard library.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"deprecatedapi/internal/service"
)

type Server struct {
	service *service.Service
	mux     *http.ServeMux
}

func New(svc *service.Service) *Server {
	server := &Server{service: svc, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/repositories", s.handleRepositories)
	s.mux.HandleFunc("GET /api/v1/symbols", s.handleSymbols)
	s.mux.HandleFunc("GET /api/v1/callers", s.handleCallers)
	s.mux.HandleFunc("GET /api/v1/call-sites", s.handleCallSites)
	s.mux.HandleFunc("GET /api/v1/reminders", s.handleReminders)
	s.mux.HandleFunc("GET /api/v1/alerts", s.handleReminders)
	s.mux.HandleFunc("GET /api/v1/groups", s.handleGroups)
	s.mux.HandleFunc("GET /api/v1/groups/{id}", s.handleGroup)
	s.mux.HandleFunc("GET /api/v1/migration-groups", s.handleGroups)
	s.mux.HandleFunc("GET /api/v1/migration-groups/{id}", s.handleGroup)
	s.mux.HandleFunc("POST /api/v1/groups/confirm", s.handleConfirmGroups)
	s.mux.HandleFunc("POST /api/v1/migration-groups/confirm", s.handleConfirmGroups)
	s.mux.HandleFunc("POST /api/v1/migrations/confirm", s.handleConfirmGroups)
	s.mux.HandleFunc("POST /api/v1/groups/{id}/status", s.handleGroupStatus)
	s.mux.HandleFunc("POST /api/v1/migration-groups/{id}/status", s.handleGroupStatus)
	s.mux.HandleFunc("GET /api/v1/call-snapshots", s.handleCallSnapshots)
	s.mux.HandleFunc("POST /api/v1/snapshots", s.handleCreateSnapshot)
	s.mux.HandleFunc("GET /api/v1/snapshots", s.handleSnapshots)
	s.mux.HandleFunc("GET /api/v1/snapshots/{id}", s.handleSnapshot)
	s.mux.HandleFunc("POST /api/v1/callers/{id}/upgrade", s.handleUpgrade)
	s.mux.HandleFunc("POST /api/v1/symbols/relocate", s.handleRelocate)
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain exactly one JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) {
		writeJSON(w, serviceErr.StatusCode, map[string]any{
			"error": map[string]string{
				"code":    serviceErr.Code,
				"message": serviceErr.Message,
			},
		})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": map[string]string{
			"code":    "internal_error",
			"message": err.Error(),
		},
	})
}
