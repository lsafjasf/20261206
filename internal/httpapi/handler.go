package httpapi

import (
	"encoding/json"
	"net/http"

	"tooltrace/internal/service"
)

// Handler bundles the service with the HTTP routes.
type Handler struct {
	svc *service.Service
}

func New(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

// Routes registers every endpoint on a Go 1.22+ pattern mux.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("POST /query", h.query)
	mux.HandleFunc("GET /lineage", h.lineage)
	mux.HandleFunc("POST /cache/evict", h.evict)
	return mux
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) query(w http.ResponseWriter, r *http.Request) {
	var q service.Query
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		writeError(w, http.StatusBadRequest, "decode query: "+err.Error())
		return
	}
	result, err := h.svc.Query(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusBadGateway, "tool call failed: "+err.Error())
		return
	}
	if err := h.svc.SaveLineage(); err != nil {
		writeError(w, http.StatusInternalServerError, "persist lineage: "+err.Error())
		return
	}
	if r.URL.Query().Get("expand") == "1" {
		writeJSON(w, http.StatusOK, expandedResponse{
			ID:       result.ID,
			Content:  result.Content,
			SourceID: result.SourceID,
			CacheHit: result.CacheHit,
			Degraded: result.Degraded,
			Evidence: result.Evidence,
		})
		return
	}
	writeJSON(w, http.StatusOK, compact(result))
}

func (h *Handler) lineage(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Lineage())
}

type evictRequest struct {
	ResultID string `json:"resultId"`
	Reason   string `json:"reason"`
}

func (h *Handler) evict(w http.ResponseWriter, r *http.Request) {
	var req evictRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "decode eviction: "+err.Error())
		return
	}
	if req.Reason == "" {
		req.Reason = "manual"
	}
	if err := h.svc.Evict(req.ResultID, req.Reason); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err := h.svc.SaveLineage(); err != nil {
		writeError(w, http.StatusInternalServerError, "persist lineage: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "evicted", "resultId": req.ResultID})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
