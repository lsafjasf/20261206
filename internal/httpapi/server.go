package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"runtime"

	"datacard/internal/datacard"
)

type Server struct {
	service *datacard.Service
	mux     *http.ServeMux
}

func New(service *datacard.Service) *Server {
	server := &Server{service: service, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	mux := s.mux
	mux.HandleFunc("GET /healthz", s.handleHealth)

	mux.HandleFunc("GET /api/v1/datasets", s.handleListDatasets)
	mux.HandleFunc("GET /api/v1/datasets/{dataset}", s.handleGetDataset)

	mux.HandleFunc("GET /api/v1/schemas/{dataset}", s.handleListSchemas)
	mux.HandleFunc("GET /api/v1/schemas/{dataset}/versions/{version}", s.handleGetSchema)
	mux.HandleFunc("POST /api/v1/schemas/{dataset}/versions", s.handlePublishSchema)
	mux.HandleFunc("GET /api/v1/schema-diff/{dataset}", s.handleSchemaDiff)
	mux.HandleFunc("POST /api/v1/schemas/{dataset}/activate", s.handleActivate)
	mux.HandleFunc("POST /api/v1/schemas/{dataset}/rollback", s.handleRollback)

	mux.HandleFunc("GET /api/v1/cards", s.handleListCards)
	mux.HandleFunc("GET /api/v1/cards/{dataset}/versions/{version}", s.handleGetCard)
	mux.HandleFunc("POST /api/v1/cards/{dataset}/versions/{version}/rebuild", s.handleRebuildCard)
	mux.HandleFunc("PATCH /api/v1/cards/{dataset}/versions/{version}/fields/{field}/segments/{segment}", s.handlePatchSegment)

	mux.HandleFunc("GET /api/v1/mock-distribution/{dataset}", s.handleMockDistribution)
	mux.HandleFunc("GET /api/v1/revisions", s.handleListRevisions)
	mux.HandleFunc("GET /api/v1/events/{dataset}", s.handleListEvents)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"service":      "datacard",
		"runtime_go":   runtime.Version(),
		"library_only": "net/http + encoding/json (Go standard library)",
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		slog.Error("write json response", "error", err)
	}
}

func writeAPIError(w http.ResponseWriter, err error) {
	var apiError *datacard.APIError
	if errors.As(err, &apiError) {
		writeJSON(w, apiError.Status, map[string]any{"error": apiError})
		return
	}
	slog.Error("unhandled API error", "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": datacard.NewAPIError(http.StatusInternalServerError, "INTERNAL_ERROR", err.Error()),
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return datacard.NewAPIError(http.StatusBadRequest, "INVALID_JSON", err.Error())
	}
	return nil
}

func pathValue(r *http.Request, name string) string {
	return r.PathValue(name)
}
