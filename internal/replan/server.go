package replan

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Server exposes the reconciliation service over HTTP/JSON.
type Server struct {
	Engine *Engine
	mux    *http.ServeMux
}

// NewServer builds the HTTP handler tree around an engine.
func NewServer(e *Engine) *Server {
	s := &Server{Engine: e, mux: http.NewServeMux()}
	if e.Authz != nil {
		e.Authz.OnChange = func(ch PermChange) {
			action := "permission_revoke"
			if ch.Allowed {
				action = "permission_grant"
			}
			_ = e.Store.AppendAudit(AuditEntry{
				At: ch.At, Operator: ch.Operator, Action: action,
				Detail: "scope=" + ch.Scope,
			})
		}
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleIndex)
	s.mux.HandleFunc("POST /runs", s.handleCreateRun)
	s.mux.HandleFunc("GET /runs/{id}", s.handleGetRun)
	s.mux.HandleFunc("POST /runs/{id}/run", s.handleRun)
	s.mux.HandleFunc("POST /runs/{id}/revise", s.handleRevise)
	s.mux.HandleFunc("POST /runs/{id}/results", s.handleResults)
	s.mux.HandleFunc("GET /runs/{id}/diff", s.handleDiff)
	s.mux.HandleFunc("GET /runs/{id}/locks", s.handleListLocks)
	s.mux.HandleFunc("POST /runs/{id}/locks", s.handleAddLock)
	s.mux.HandleFunc("DELETE /runs/{id}/locks/{stepID}", s.handleRemoveLock)
	s.mux.HandleFunc("GET /runs/{id}/snapshots", s.handleListSnapshots)
	s.mux.HandleFunc("GET /runs/{id}/snapshots/{snapID}", s.handleGetSnapshot)
	s.mux.HandleFunc("POST /runs/{id}/rollbacks/{rbID}/compensate", s.handleCompensate)
	s.mux.HandleFunc("GET /permissions", s.handleGetPermissions)
	s.mux.HandleFunc("POST /permissions/grant", s.handleGrantPermission)
	s.mux.HandleFunc("POST /permissions/revoke", s.handleRevokePermission)
	s.mux.HandleFunc("GET /audit", s.handleAudit)
	s.mux.HandleFunc("POST /mock/scenario", s.handleMockScenario)
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler { return s.mux }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "非法 JSON: " + err.Error()})
		return false
	}
	return true
}

// fail maps domain sentinels to HTTP status codes.
func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, ErrBadRequest):
		code = http.StatusBadRequest
	case errors.Is(err, ErrLateResult):
		code = http.StatusConflict
	case errors.Is(err, ErrPermission):
		code = http.StatusForbidden
	case errors.Is(err, ErrLockConflict):
		code = http.StatusConflict
	default:
		msg := err.Error()
		if strings.Contains(msg, "重复") || strings.Contains(msg, "环") || strings.Contains(msg, "必填") ||
			strings.Contains(msg, "不存在的步骤") || strings.Contains(msg, "kind") || strings.Contains(msg, "version") {
			code = http.StatusBadRequest
		}
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "plansvc"})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "plansvc — 计划版本比对与选择性撤销对账",
		"endpoints": []string{
			"POST /runs", "GET /runs/{id}", "POST /runs/{id}/run",
			"POST /runs/{id}/revise", "POST /runs/{id}/results", "GET /runs/{id}/diff",
			"GET|POST /runs/{id}/locks", "DELETE /runs/{id}/locks/{stepID}",
			"GET /runs/{id}/snapshots", "GET /runs/{id}/snapshots/{snapID}",
			"POST /runs/{id}/rollbacks/{rbID}/compensate",
			"GET|POST /permissions", "POST /permissions/grant", "POST /permissions/revoke",
			"GET /audit", "POST /mock/scenario", "GET /healthz",
		},
	})
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req CreateRunRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	run, plan, err := s.Engine.CreateRun(req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"run": run, "plan": plan})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, ok := s.Engine.Store.GetRun(id)
	if !ok {
		fail(w, ErrNotFound)
		return
	}
	plan, _ := s.Engine.Store.LatestPlan(id)
	cp := s.Engine.Store.LoadCheckpoint(id)
	var snap *Snapshot
	if snaps := s.Engine.Store.SnapshotsFor(id); len(snaps) > 0 {
		latest := snaps[len(snaps)-1]
		snap = &latest
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run": run, "plan": plan, "checkpoint": cp, "snapshot": snap,
		"locks":     s.Engine.Store.LocksFor(id),
		"rollbacks": s.Engine.Store.RollbacksFor(id),
	})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Operator string `json:"operator"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	cp, err := s.Engine.Run(r.Context(), id, body.Operator)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) handleRevise(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req ReviseRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	snap, err := s.Engine.Revise(id, req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var sub ResultSubmission
	if !decodeJSON(w, r, &sub) {
		return
	}
	ev, err := s.Engine.SubmitResult(id, sub)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(), "evidence": ev, "accepted": false,
		})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "evidence": ev})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	plans := s.Engine.Store.Plans(id)
	if len(plans) == 0 {
		fail(w, fmt.Errorf("%w: %s", ErrNotFound, id))
		return
	}
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	oldP, newP := pickTwoPlans(plans, from, to)
	if oldP == nil || newP == nil {
		fail(w, ErrBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": id, "from": oldP.Version, "to": newP.Version,
		"changes":          DiffPlans(oldP, newP),
		"old_dependencies": DependencyEdges(oldP),
		"new_dependencies": DependencyEdges(newP),
	})
}

func pickTwoPlans(plans []Plan, from, to string) (*Plan, *Plan) {
	byVersion := map[string]Plan{}
	for _, p := range plans {
		byVersion[p.Version] = p
	}
	if from != "" && to != "" {
		op, ok1 := byVersion[from]
		np, ok2 := byVersion[to]
		if ok1 && ok2 {
			return &op, &np
		}
		return nil, nil
	}
	if len(plans) < 2 {
		p := plans[0]
		return &p, &p
	}
	return &plans[len(plans)-2], &plans[len(plans)-1]
}
