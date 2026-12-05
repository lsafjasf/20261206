package svc

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Service bundles the stores and the executor behind the HTTP API.
type Service struct {
	Store *Store
	Perms *PermissionStore
	Exec  *Executor
}

func NewService(dataDir string) (*Service, error) {
	store, err := NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	perms, err := LoadPermissions(dataDir + "/permissions.json")
	if err != nil {
		return nil, err
	}
	svc := &Service{Store: store, Perms: perms}
	svc.Exec = NewExecutor(perms, store, nil)
	perms.OnChange = func(c PermChange) {
		_ = store.AppendAudit(AuditEntry{
			At: c.At, Operator: c.Operator, Action: c.Action, Scope: c.Scope,
		})
	}
	return svc, nil
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tasks", s.createTask)
	mux.HandleFunc("GET /tasks/{id}", s.getTask)
	mux.HandleFunc("POST /tasks/{id}/run", s.runTask)
	mux.HandleFunc("POST /tasks/{id}/resume", s.resumeTask)
	mux.HandleFunc("POST /tasks/{id}/results", s.submitResult)
	mux.HandleFunc("GET /tasks/{id}/replay", s.replayTask)
	mux.HandleFunc("GET /permissions", s.getPermissions)
	mux.HandleFunc("POST /permissions/grant", s.grantPermission)
	mux.HandleFunc("POST /permissions/revoke", s.revokePermission)
	mux.HandleFunc("GET /audit", s.getAudit)
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, ErrRevoked):
		code = http.StatusForbidden
	case errors.Is(err, ErrTargetMismatch), errors.Is(err, ErrLeaseInvalid), errors.Is(err, ErrLateResult):
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return false
	}
	return true
}

func (s *Service) createTask(w http.ResponseWriter, r *http.Request) {
	var t Task
	if !decode(w, r, &t) {
		return
	}
	if t.ID == "" {
		t.ID = newID("task")
	}
	if _, err := topoOrder(t.Nodes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	t.State = TaskPending
	t.CreatedAt = time.Now()
	if err := s.Store.SaveTask(&t); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Service) getTask(w http.ResponseWriter, r *http.Request) {
	t, cp, err := s.loadBoth(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": t, "checkpoint": cp})
}

func (s *Service) runTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operator string `json:"operator"`
	}
	if !decode(w, r, &body) {
		return
	}
	cp, err := s.Exec.Run(r.Context(), r.PathValue("id"), body.Operator)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *Service) resumeTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operator       string   `json:"operator"`
		ConfirmTargets []string `json:"confirmTargets"`
	}
	if !decode(w, r, &body) {
		return
	}
	lease, err := s.Exec.Resume(r.PathValue("id"), body.Operator, body.ConfirmTargets)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lease)
}

func (s *Service) submitResult(w http.ResponseWriter, r *http.Request) {
	var res Result
	if !decode(w, r, &res) {
		return
	}
	if err := s.Exec.SubmitResult(r.PathValue("id"), res); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Service) replayTask(w http.ResponseWriter, r *http.Request) {
	t, cp, err := s.loadBoth(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, BuildReplay(t, cp, s.Perms))
}

func (s *Service) getPermissions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Perms.Snapshot())
}

func (s *Service) permChange(w http.ResponseWriter, r *http.Request, grant bool) {
	var body struct {
		Scope    Scope  `json:"scope"`
		Operator string `json:"operator"`
	}
	if !decode(w, r, &body) {
		return
	}
	var (
		snap PermissionSnapshot
		err  error
	)
	if grant {
		snap, err = s.Perms.Grant(body.Scope, body.Operator)
	} else {
		snap, err = s.Perms.Revoke(body.Scope, body.Operator)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Service) grantPermission(w http.ResponseWriter, r *http.Request) {
	s.permChange(w, r, true)
}

func (s *Service) revokePermission(w http.ResponseWriter, r *http.Request) {
	s.permChange(w, r, false)
}

func (s *Service) getAudit(w http.ResponseWriter, _ *http.Request) {
	entries, err := s.Store.Audit()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Service) loadBoth(id string) (*Task, *Checkpoint, error) {
	t, err := s.Store.LoadTask(id)
	if err != nil {
		return nil, nil, err
	}
	cp, err := s.Store.LoadCheckpoint(id, t)
	if err != nil {
		return nil, nil, err
	}
	return t, cp, nil
}
