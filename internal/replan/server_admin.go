package replan

import (
	"encoding/json"
	"net/http"
)

func (s *Server) handleListLocks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.Engine.Store.GetRun(id); !ok {
		fail(w, ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locks": s.Engine.Store.LocksFor(id)})
}

func (s *Server) handleAddLock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		StepID   string `json:"step_id"`
		Reason   string `json:"reason"`
		LockedBy string `json:"locked_by"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.StepID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "step_id 必填"})
		return
	}
	lock, err := s.Engine.AddLock(id, req.StepID, req.Reason, req.LockedBy)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, lock)
}

func (s *Server) handleRemoveLock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	stepID := r.PathValue("stepID")
	var body struct {
		Operator string `json:"operator"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if err := s.Engine.RemoveLock(id, stepID, body.Operator); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "unlocked", "step_id": stepID})
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": s.Engine.Store.SnapshotsFor(id)})
}

func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request) {
	snapID := r.PathValue("snapID")
	snap, ok := s.Engine.Store.SnapshotByID(snapID)
	if !ok {
		fail(w, ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleCompensate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rbID := r.PathValue("rbID")
	var body struct {
		Operator string `json:"operator"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	rb, err := s.Engine.ApplyRollback(id, rbID, body.Operator)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": err.Error(), "rollback": rb})
		return
	}
	writeJSON(w, http.StatusOK, rb)
}

func (s *Server) handleGetPermissions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.Engine.Authz.Version(),
		"grants":  s.Engine.Authz.Snapshot(),
	})
}

func (s *Server) handleGrantPermission(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scope    string `json:"scope"`
		Operator string `json:"operator"`
	}
	if !decodeJSON(w, r, &req) || req.Scope == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "scope 必填"})
		return
	}
	ch, err := s.Engine.Authz.Grant(req.Scope, req.Operator)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleRevokePermission(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scope    string `json:"scope"`
		Operator string `json:"operator"`
	}
	if !decodeJSON(w, r, &req) || req.Scope == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "scope 必填"})
		return
	}
	ch, err := s.Engine.Authz.Revoke(req.Scope, req.Operator)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleAudit(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"audit": s.Engine.Store.AuditLog()})
}

func (s *Server) handleMockScenario(w http.ResponseWriter, r *http.Request) {
	report, err := RunConflictScenario(r.Context(), s.Engine.Store, s.Engine.Authz)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
