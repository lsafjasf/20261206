// Package httpapi 暴露仲裁服务的 JSON HTTP 接口。
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"arbiter/internal/domain"
	"arbiter/internal/service"
	"arbiter/internal/store"
)

// Handler 持有路由与服务依赖。
type Handler struct {
	svc *service.Service
	mux *http.ServeMux
}

// New 构建路由。
func New(svc *service.Service) *Handler {
	h := &Handler{svc: svc, mux: http.NewServeMux()}
	h.routes()
	return h
}

// ServeHTTP 实现 http.Handler。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /healthz", h.health)
	h.mux.HandleFunc("POST /api/sessions", h.createSession)
	h.mux.HandleFunc("GET /api/sessions/{id}", h.getSession)
	h.mux.HandleFunc("POST /api/sessions/{id}/steps", h.addStep)
	h.mux.HandleFunc("POST /api/sessions/{id}/finalize", h.finalizeSession)
	h.mux.HandleFunc("POST /api/sessions/{id}/abandon", h.abandonSession)
	h.mux.HandleFunc("GET /api/sessions/{id}/comparison", h.compareSession)

	h.mux.HandleFunc("GET /api/items", h.listItems)
	h.mux.HandleFunc("GET /api/items/{claimId}/{citationId}/{version}", h.getItem)
	h.mux.HandleFunc("POST /api/decisions", h.decide)
	h.mux.HandleFunc("POST /api/dissents", h.dissent)
	h.mux.HandleFunc("POST /api/rollbacks", h.rollback)

	h.mux.HandleFunc("POST /api/mock/contradictions", h.ingestMock)
	h.mux.HandleFunc("GET /api/outbox", h.listOutbox)
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	var req service.CreateSessionRequest
	if !decode(w, r, &req) {
		return
	}
	session, err := h.svc.CreateSession(req)
	respond(w, session, err)
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	session, err := h.svc.GetSession(r.PathValue("id"))
	respond(w, session, err)
}

func (h *Handler) addStep(w http.ResponseWriter, r *http.Request) {
	var req service.AddStepRequest
	if !decode(w, r, &req) {
		return
	}
	req.SessionID = r.PathValue("id")
	session, comparison, err := h.svc.AddStep(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"session":    session,
		"comparison": comparison,
	})
}

func (h *Handler) finalizeSession(w http.ResponseWriter, r *http.Request) {
	session, err := h.svc.FinalizeSession(r.PathValue("id"))
	respond(w, session, err)
}

func (h *Handler) abandonSession(w http.ResponseWriter, r *http.Request) {
	session, err := h.svc.AbandonSession(r.PathValue("id"))
	respond(w, session, err)
}

func (h *Handler) compareSession(w http.ResponseWriter, r *http.Request) {
	comparison, err := h.svc.CompareSession(r.PathValue("id"))
	respond(w, comparison, err)
}

func (h *Handler) listItems(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListItems())
}

func (h *Handler) getItem(w http.ResponseWriter, r *http.Request) {
	key := domain.ChainKey{
		ClaimID:       r.PathValue("claimId"),
		CitationID:    r.PathValue("citationId"),
		AnnotationVer: r.PathValue("version"),
	}
	item, err := h.svc.GetItem(key)
	respond(w, item, err)
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request) {
	var req service.DecideRequest
	if !decode(w, r, &req) {
		return
	}
	item, err := h.svc.Decide(req)
	respond(w, item, err)
}

func (h *Handler) dissent(w http.ResponseWriter, r *http.Request) {
	var req service.DissentRequest
	if !decode(w, r, &req) {
		return
	}
	item, err := h.svc.Dissent(req)
	respond(w, item, err)
}

func (h *Handler) rollback(w http.ResponseWriter, r *http.Request) {
	var req service.RollbackRequest
	if !decode(w, r, &req) {
		return
	}
	item, err := h.svc.Rollback(req)
	respond(w, item, err)
}

func (h *Handler) ingestMock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClaimID    string `json:"claimId"`
		CitationID string `json:"citationId"`
		Version    string `json:"annotationVersion"`
	}
	if !decode(w, r, &req) {
		return
	}
	item, contradiction, err := h.svc.IngestMockContradiction(req.ClaimID, req.CitationID, req.Version)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"item":          item,
		"contradiction": contradiction,
	})
}

func (h *Handler) listOutbox(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListOutbox())
}

func decode(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return false
	}
	return true
}

func respond(w http.ResponseWriter, value interface{}, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrInvalid):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, status int, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
