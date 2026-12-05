package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"claim-timeline/internal/domain"
	"claim-timeline/internal/mock"
	"claim-timeline/internal/service"
)

type Handler struct {
	service *service.Service
}

type errorResponse struct {
	Error string `json:"error"`
}

func New(serviceAPI *service.Service) http.Handler {
	handler := &Handler{service: serviceAPI}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", handler.health)
	mux.HandleFunc("GET /api/claims", handler.listClaims)
	mux.HandleFunc("POST /api/claims", handler.ingest)
	mux.HandleFunc("GET /api/claims/{id}", handler.getClaim)
	mux.HandleFunc("POST /api/claims/merge", handler.merge)
	mux.HandleFunc("POST /api/claims/split", handler.split)
	mux.HandleFunc("POST /api/claims/confirm", handler.confirm)
	mux.HandleFunc("GET /api/operations", handler.operations)
	mux.HandleFunc("POST /api/mock/load", handler.loadMock)
	return mux
}

func (h *Handler) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) listClaims(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, h.service.Snapshot())
}

func (h *Handler) getClaim(writer http.ResponseWriter, request *http.Request) {
	claim, ok := h.service.GetClaim(request.PathValue("id"))
	if !ok {
		writeError(writer, http.StatusNotFound, service.ErrClaimNotFound)
		return
	}
	writeJSON(writer, http.StatusOK, claim)
}

func (h *Handler) ingest(writer http.ResponseWriter, request *http.Request) {
	var input domain.RecordInput
	if !decode(writer, request, &input) {
		return
	}
	claim, operation, err := h.service.Ingest(input, reasonFromHeader(request))
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"claim": claim, "operation": operation})
}

func (h *Handler) merge(writer http.ResponseWriter, request *http.Request) {
	var payload service.MergeRequest
	if !decode(writer, request, &payload) {
		return
	}
	claims, operation, err := h.service.Merge(payload)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"claims": claims, "operation": operation})
}

func (h *Handler) split(writer http.ResponseWriter, request *http.Request) {
	var payload service.SplitRequest
	if !decode(writer, request, &payload) {
		return
	}
	claims, operation, err := h.service.Split(payload)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"claims": claims, "operation": operation})
}

func (h *Handler) confirm(writer http.ResponseWriter, request *http.Request) {
	var payload service.ConfirmRequest
	if !decode(writer, request, &payload) {
		return
	}
	claim, operation, err := h.service.Confirm(payload)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"claim": claim, "operation": operation})
}

func (h *Handler) operations(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, h.service.Snapshot().Operations)
}

func (h *Handler) loadMock(writer http.ResponseWriter, request *http.Request) {
	if err := mock.Load(h.service, reasonFromHeader(request)); err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, h.service.Snapshot())
}

func decode(writer http.ResponseWriter, request *http.Request, target any) bool {
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(writer, http.StatusBadRequest, err)
		return false
	}
	return true
}

func reasonFromHeader(request *http.Request) string {
	reason := strings.TrimSpace(request.Header.Get("X-Action-Reason"))
	if reason == "" {
		return "http request"
	}
	return reason
}

func writeServiceError(writer http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, service.ErrClaimNotFound) {
		status = http.StatusNotFound
	}
	if errors.Is(err, service.ErrDuplicateRecord) {
		status = http.StatusConflict
	}
	if errors.Is(err, service.ErrIncompatibleMerge) {
		status = http.StatusUnprocessableEntity
	}
	writeError(writer, status, err)
}

func writeError(writer http.ResponseWriter, status int, err error) {
	writeJSON(writer, status, errorResponse{Error: err.Error()})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
