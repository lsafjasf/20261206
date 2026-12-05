package api

import (
	"errors"
	"net/http"
	"time"

	"deadlockctl/internal/coordinator"
)

type createTaskReq struct {
	ID     string             `json:"id"`
	Caller coordinator.Caller `json:"caller"`
	Detail string             `json:"detail"`
}

type checkpointReq struct {
	Safe   bool   `json:"safe"`
	Detail string `json:"detail"`
}

type resumeReq struct {
	CheckpointID string `json:"checkpoint_id"`
	Detail       string `json:"detail"`
}

type cancelReq struct {
	Detail string `json:"detail"`
}

type acquireReq struct {
	Lease       string `json:"lease"`
	Reason      string `json:"reason"`
	TTLSeconds  int    `json:"ttl_seconds"`
	WaitSeconds int    `json:"wait_seconds"`
}

type releaseReq struct {
	TaskID string `json:"task_id"`
	Detail string `json:"detail"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, "health", map[string]string{"status": "ok"})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, "state", s.Engine.Snapshot())
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	version, err := parseInt(r.PathValue("version"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_version", err.Error())
		return
	}
	snap, err := s.Store.LoadVersion(version)
	if err != nil {
		s.writeError(w, http.StatusNotFound, "snapshot_not_found", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, "snapshot", snap)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.Engine.Task(r.PathValue("id"))
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "task", task)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	task, err := s.Engine.RegisterTask(req.ID, req.Caller, req.Detail)
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, "task", task)
}

func (s *Server) handleCheckpoint(w http.ResponseWriter, r *http.Request) {
	var req checkpointReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	cp, err := s.Engine.AddCheckpoint(r.PathValue("id"), req.Safe, req.Detail)
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, "checkpoint", cp)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	var req resumeReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	task, err := s.Engine.Resume(r.PathValue("id"), req.CheckpointID, req.Detail)
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "task", task)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	res, err := s.Engine.CancelTask(r.PathValue("id"), req.Detail)
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "resolution", res)
}

func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req cancelReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := s.Engine.CompleteTask(r.PathValue("id"), req.Detail); err != nil {
		s.mapError(w, err)
		return
	}
	task, _ := s.Engine.Task(r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, "task", task)
}

func (s *Server) handleAcquire(w http.ResponseWriter, r *http.Request) {
	var req acquireReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	err := s.Engine.AcquireLease(r.PathValue("id"), req.Lease, req.Reason,
		time.Duration(req.TTLSeconds)*time.Second,
		time.Duration(req.WaitSeconds)*time.Second)
	if err != nil {
		var deadlock *coordinator.DeadlockError
		if errors.As(err, &deadlock) {
			report := s.Engine.Analyze()
			s.writeJSON(w, http.StatusConflict, "deadlock", report)
			return
		}
		s.mapError(w, err)
		return
	}
	task, _ := s.Engine.Task(r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, "task", task)
}

func (s *Server) handleRelease(w http.ResponseWriter, r *http.Request) {
	var req releaseReq
	if err := decode(r, &req); err != nil {
		s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := s.Engine.ReleaseLease(req.TaskID, r.PathValue("name"),
		"manual_release", req.Detail); err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "state", s.Engine.Snapshot())
}

func (s *Server) mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, coordinator.ErrNotFound):
		s.writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, coordinator.ErrAlreadyExists):
		s.writeError(w, http.StatusConflict, "already_exists", err.Error())
	case errors.Is(err, coordinator.ErrIllegalResume):
		s.writeError(w, http.StatusUnprocessableEntity, "illegal_resume", err.Error())
	default:
		s.writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
