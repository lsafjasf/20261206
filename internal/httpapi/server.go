package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"reviewqueue/internal/dispatch"
)

type Server struct {
	service *dispatch.Service
	mux     *http.ServeMux
}

func New(service *dispatch.Service) *Server {
	server := &Server{service: service, mux: http.NewServeMux()}
	server.mux.HandleFunc("GET /healthz", server.health)
	server.mux.HandleFunc("GET /api/reviewers", server.reviewers)
	server.mux.HandleFunc("GET /api/workloads", server.workloads)
	server.mux.HandleFunc("GET /api/tasks", server.tasks)
	server.mux.HandleFunc("GET /api/tasks/{id}", server.task)
	server.mux.HandleFunc("GET /api/tasks/{id}/decision", server.decision)
	server.mux.HandleFunc("POST /api/tasks/{id}/assign", server.assign)
	server.mux.HandleFunc("POST /api/tasks/{id}/transfer", server.transfer)
	server.mux.HandleFunc("POST /api/reviewers/{id}/leave", server.leave)
	server.mux.HandleFunc("GET /api/archive", server.archive)
	return server
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) reviewers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Reviewers())
}

func (s *Server) workloads(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Workloads())
}

func (s *Server) tasks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Tasks())
}

func (s *Server) task(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, task := range s.service.Tasks() {
		if task.ID == id {
			writeJSON(w, http.StatusOK, task)
			return
		}
	}
	writeError(w, fmt.Errorf("%w: task %q", dispatch.ErrNotFound, id))
}

func (s *Server) decision(w http.ResponseWriter, r *http.Request) {
	decision, err := s.service.Decision(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

type assignRequest struct {
	ReviewerID string `json:"reviewerId"`
	Actor      string `json:"actor"`
	Reason     string `json:"reason"`
}

func (s *Server) assign(w http.ResponseWriter, r *http.Request) {
	var body assignRequest
	if err := decodeBody(w, r, &body); err != nil {
		writeError(w, fmt.Errorf("%w: %v", dispatch.ErrInvalidArgument, err))
		return
	}
	result, err := s.service.Assign(r.PathValue("id"), body.ReviewerID, body.Actor, body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type transferRequest struct {
	ToReviewerID string `json:"toReviewerId"`
	Actor        string `json:"actor"`
	Reason       string `json:"reason"`
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request) {
	var body transferRequest
	if err := decodeBody(w, r, &body); err != nil {
		writeError(w, fmt.Errorf("%w: %v", dispatch.ErrInvalidArgument, err))
		return
	}
	result, err := s.service.Transfer(r.PathValue("id"), body.ToReviewerID, body.Actor, body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type leaveRequest struct {
	Actor  string `json:"actor"`
	Reason string `json:"reason"`
}

func (s *Server) leave(w http.ResponseWriter, r *http.Request) {
	var body leaveRequest
	if err := decodeBody(w, r, &body); err != nil {
		writeError(w, fmt.Errorf("%w: %v", dispatch.ErrInvalidArgument, err))
		return
	}
	result, err := s.service.Leave(r.PathValue("id"), body.Actor, body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) archive(w http.ResponseWriter, r *http.Request) {
	records := s.service.Archive().List(r.URL.Query().Get("taskId"))
	writeJSON(w, http.StatusOK, map[string]any{
		"archiveFile": s.service.Archive().FilePath(),
		"records":     records,
	})
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

type errorResponse struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, dispatch.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, dispatch.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, dispatch.ErrInvalidArgument):
		status, code = http.StatusBadRequest, "invalid_argument"
	case errors.Is(err, dispatch.ErrNoCandidate):
		status, code = http.StatusUnprocessableEntity, "no_eligible_candidate"
	}
	writeJSON(w, status, errorResponse{Error: apiError{Code: code, Message: err.Error()}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
