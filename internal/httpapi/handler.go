// Package httpapi exposes the import workflow over net/http with no external
// router or web framework.
package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"csvimport/internal/model"
	"csvimport/internal/session"
)

// Handler wires the session manager to HTTP routes.
type Handler struct {
	manager *session.Manager
	mux     *http.ServeMux
}

func New(manager *session.Manager) *Handler {
	h := &Handler{manager: manager, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /api/mocks", h.listMocks)
	h.mux.HandleFunc("POST /api/sessions", h.createSession)
	h.mux.HandleFunc("GET /api/sessions", h.listSessions)
	h.mux.HandleFunc("GET /api/sessions/{id}", h.getSession)
	h.mux.HandleFunc("POST /api/sessions/{id}/reparse", h.reparse)
	h.mux.HandleFunc("GET /api/sessions/{id}/checkpoints", h.checkpoints)
	h.mux.HandleFunc("PUT /api/sessions/{id}/columns/{index}", h.mapColumn)
	h.mux.HandleFunc("POST /api/sessions/{id}/columns/{index}/confirm", h.confirmColumn)
	h.mux.HandleFunc("GET /api/sessions/{id}/badrows", h.badRows)
	h.mux.HandleFunc("POST /api/sessions/{id}/approve", h.approve)
	h.mux.HandleFunc("POST /api/sessions/{id}/reject", h.reject)
	h.mux.HandleFunc("GET /api/archives/{id}", h.archive)
}

func (h *Handler) listMocks(w http.ResponseWriter, r *http.Request) {
	files, err := h.manager.Mocks().List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}

type createRequest struct {
	File string `json:"file"`
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.File) == "" {
		writeError(w, http.StatusBadRequest, errors.New("file is required"))
		return
	}
	s, err := h.manager.Create(req.File)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := h.manager.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, sessions)
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	s, err := h.manager.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

type reparseRequest struct {
	Encoding  model.Encoding `json:"encoding"`
	Delimiter string         `json:"delimiter"`
	Note      string         `json:"note"`
}

func (h *Handler) reparse(w http.ResponseWriter, r *http.Request) {
	var req reparseRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	delim, err := singleRune(req.Delimiter)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s, err := h.manager.Reparse(r.PathValue("id"), req.Encoding, delim, req.Note)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) checkpoints(w http.ResponseWriter, r *http.Request) {
	s, err := h.manager.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Checkpoints)
}

type mapColumnRequest struct {
	MappedField string `json:"mappedField"`
}

func (h *Handler) mapColumn(w http.ResponseWriter, r *http.Request) {
	index, ok := pathIndex(r)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("invalid column index"))
		return
	}
	var req mapColumnRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s, err := h.manager.MapColumn(r.PathValue("id"), index, req.MappedField)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) confirmColumn(w http.ResponseWriter, r *http.Request) {
	index, ok := pathIndex(r)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("invalid column index"))
		return
	}
	s, err := h.manager.ConfirmColumn(r.PathValue("id"), index)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) badRows(w http.ResponseWriter, r *http.Request) {
	rows, err := h.manager.BadRows(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

type decisionRequest struct {
	Operator string `json:"operator"`
	Note     string `json:"note"`
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	h.decision(w, r, true)
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) {
	h.decision(w, r, false)
}

func (h *Handler) decision(w http.ResponseWriter, r *http.Request, approve bool) {
	var req decisionRequest
	if r.ContentLength != 0 {
		if err := decodeBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	operator := req.Operator
	if operator == "" {
		operator = "operator"
	}
	var (
		s   *model.Session
		err error
	)
	if approve {
		s, err = h.manager.Approve(r.PathValue("id"), operator, req.Note)
	} else {
		s, err = h.manager.Reject(r.PathValue("id"), operator, req.Note)
	}
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	s, err := h.manager.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionArchive": s.ArchivePath,
		"badRowsArchive": s.BadRowsPath,
		"evidence":       s.Evidence,
		"confirmations":  s.Confirmations,
	})
}
