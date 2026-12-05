// Package httpapi 暴露待确认问题服务的 JSON HTTP 接口。
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"pendingq/internal/service"
)

type Server struct {
	svc *service.Service
	mux *http.ServeMux
}

func New(svc *service.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("POST /tasks", s.createTask)
	s.mux.HandleFunc("GET /tasks/{id}", s.getTask)
	s.mux.HandleFunc("GET /tasks/{id}/plans", s.listPlans)
	s.mux.HandleFunc("POST /tasks/{id}/plans", s.addPlan)
	s.mux.HandleFunc("POST /tasks/{id}/intake", s.intake)
	s.mux.HandleFunc("GET /tasks/{id}/queue", s.queue)
	s.mux.HandleFunc("GET /tasks/{id}/questions", s.listQuestions)
	s.mux.HandleFunc("POST /tasks/{id}/evidence", s.evidence)
	s.mux.HandleFunc("GET /tasks/{id}/evidence", s.listEvidence)
	s.mux.HandleFunc("POST /tasks/{id}/diffs/resolve", s.resolveDiff)
	s.mux.HandleFunc("GET /tasks/{id}/diffs", s.listDiffs)
	s.mux.HandleFunc("GET /tasks/{id}/batches", s.listBatches)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrVersionStale):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var in service.CreateTaskInput
	if err := decode(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	task, err := s.svc.CreateTask(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.svc.GetTask(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.svc.ListPlans(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plans)
}

func (s *Server) addPlan(w http.ResponseWriter, r *http.Request) {
	var in service.AddPlanInput
	if err := decode(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	in.TaskID = r.PathValue("id")
	plan, err := s.svc.AddPlan(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *Server) intake(w http.ResponseWriter, r *http.Request) {
	var in service.IntakeInput
	if err := decode(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	in.TaskID = r.PathValue("id")
	result, err := s.svc.Intake(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	items, err := s.svc.PendingQueue(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) listQuestions(w http.ResponseWriter, r *http.Request) {
	qs, err := s.svc.ListQuestions(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, qs)
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request) {
	var in service.EvidenceInput
	if err := decode(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	in.TaskID = r.PathValue("id")
	ev, err := s.svc.ApplyEvidence(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) listEvidence(w http.ResponseWriter, r *http.Request) {
	evs, err := s.svc.ListEvidence(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

func (s *Server) resolveDiff(w http.ResponseWriter, r *http.Request) {
	var in service.ResolveDiffInput
	if err := decode(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	in.TaskID = r.PathValue("id")
	rcpt, q, err := s.svc.ResolveDiff(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipt": rcpt, "question": q})
}

func (s *Server) listDiffs(w http.ResponseWriter, r *http.Request) {
	diffs, err := s.svc.ListDiffs(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diffs)
}

func (s *Server) listBatches(w http.ResponseWriter, r *http.Request) {
	batches, err := s.svc.ListBatches(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batches)
}
