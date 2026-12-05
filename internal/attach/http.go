package attach

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type HTTPServer struct {
	service *Service
	mux     *http.ServeMux
}

func NewHTTPServer(service *Service) *HTTPServer {
	server := &HTTPServer{service: service, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (h *HTTPServer) Handler() http.Handler { return h.mux }

func (h *HTTPServer) ListenAndServe(addr string) error {
	return http.ListenAndServe(addr, h.mux)
}

func (h *HTTPServer) routes() {
	h.mux.HandleFunc("GET /healthz", h.health)
	h.mux.HandleFunc("GET /v1/state", h.state)
	h.mux.HandleFunc("POST /v1/tasks", h.createTask)
	h.mux.HandleFunc("GET /v1/tasks", h.listTasks)
	h.mux.HandleFunc("GET /v1/tasks/{id}", h.getTask)
	h.mux.HandleFunc("POST /v1/tasks/{id}/status", h.updateTaskStatus)
	h.mux.HandleFunc("POST /v1/tasks/{id}/refs", h.attachTaskRef)

	h.mux.HandleFunc("POST /v1/attachments", h.uploadAttachment)
	h.mux.HandleFunc("GET /v1/attachments", h.listAttachments)
	h.mux.HandleFunc("GET /v1/attachments/{id}", h.getAttachment)
	h.mux.HandleFunc("GET /v1/attachments/{id}/content", h.readAttachmentContent)
	h.mux.HandleFunc("GET /v1/copies/{id}/content", h.readCopyContent)
	h.mux.HandleFunc("DELETE /v1/copies/{id}", h.deleteCopy)
	h.mux.HandleFunc("POST /v1/copies/{id}/reconcile", h.reconcileCopy)

	h.mux.HandleFunc("POST /v1/cleanups", h.cleanup)
	h.mux.HandleFunc("GET /v1/callbacks", h.listCallbacks)
	h.mux.HandleFunc("GET /v1/cleanups", h.listCleanups)
}

func (h *HTTPServer) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"ok": true, "service": "attachsvc"})
}

func (h *HTTPServer) state(writer http.ResponseWriter, _ *http.Request) {
	store := h.service.Store()
	writeJSON(writer, http.StatusOK, map[string]any{
		"tasks":       len(store.ListTasks()),
		"attachments": len(h.service.ListAttachments()),
		"copies":      len(store.ListCopies()),
		"callbacks":   len(store.ListCallbacks()),
		"cleanups":    len(store.ListCleanups()),
		"blob_refs":   store.BlobRefsSnapshot(),
	})
}

func (h *HTTPServer) createTask(writer http.ResponseWriter, request *http.Request) {
	var input CreateTaskInput
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	task, err := h.service.CreateTask(input)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, task)
}

func (h *HTTPServer) listTasks(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"items": h.service.Store().ListTasks()})
}

func (h *HTTPServer) getTask(writer http.ResponseWriter, request *http.Request) {
	task, err := h.service.GetTask(request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, task)
}

type taskStatusRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (h *HTTPServer) updateTaskStatus(writer http.ResponseWriter, request *http.Request) {
	var input taskStatusRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	task, err := h.service.UpdateTaskStatus(request.PathValue("id"), input.Status, input.Reason)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, task)
}

type taskRefRequest struct {
	AttachmentID string `json:"attachment_id"`
	CopyID       string `json:"copy_id"`
}

func (h *HTTPServer) attachTaskRef(writer http.ResponseWriter, request *http.Request) {
	var input taskRefRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	task, err := h.service.AttachTaskReference(request.PathValue("id"), input.AttachmentID, input.CopyID)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, task)
}

func (h *HTTPServer) listAttachments(writer http.ResponseWriter, _ *http.Request) {
	attachments := h.service.ListAttachments()
	writeJSON(writer, http.StatusOK, map[string]any{"items": attachments})
}

type attachmentDetail struct {
	Attachment *Attachment `json:"attachment"`
	Copies     []*Copy     `json:"copies"`
	Callbacks  []*Callback `json:"callbacks,omitempty"`
}

func (h *HTTPServer) getAttachment(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	attachment, err := h.service.GetAttachment(id)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	detail := attachmentDetail{
		Attachment: attachment,
		Copies:     h.service.Store().CopiesForAttachment(id),
	}
	for _, callback := range h.service.Store().ListCallbacks() {
		if callback.AttachmentID == id {
			detail.Callbacks = append(detail.Callbacks, callback)
		}
	}
	writeJSON(writer, http.StatusOK, detail)
}

func (h *HTTPServer) listCallbacks(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"items": h.service.Store().ListCallbacks()})
}

func (h *HTTPServer) listCleanups(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"items": h.service.Store().ListCleanups()})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func decodeJSON(request *http.Request, destination any) error {
	decoder := json.NewDecoder(request.Body)
	if err := decoder.Decode(destination); err != nil {
		return &HTTPError{Status: http.StatusBadRequest, Code: "invalid_json", Message: err.Error()}
	}
	return nil
}

type HTTPError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *HTTPError) Error() string { return e.Code + ": " + e.Message }

func writeError(writer http.ResponseWriter, request *http.Request, err error) {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		writeJSON(writer, httpErr.Status, map[string]any{"error": httpErr})
		return
	}
	status, code := mapServiceError(err)
	writeJSON(writer, status, map[string]any{"error": &HTTPError{Status: status, Code: code, Message: err.Error()}})
}

func mapServiceError(err error) (int, string) {
	switch {
	case errors.Is(err, ErrInvalidRequest):
		return http.StatusBadRequest, "invalid_request"
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, ErrConflict), errors.Is(err, ErrCopyDeleted):
		return http.StatusConflict, "conflict"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "timeout"
	case strings.Contains(err.Error(), "context deadline exceeded"):
		return http.StatusGatewayTimeout, "timeout"
	default:
		return http.StatusInternalServerError, "internal_error"
	}
}
