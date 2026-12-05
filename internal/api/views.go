package api

import (
	"encoding/json"
	"net/http"

	"reconcile/internal/domain"
)

// taskView 并列展示本地任务状态与外部真实结果。
// v2 在 v1 基础上额外返回完整历史快照，便于恢复后审计。
type taskView struct {
	Version        string                `json:"version"`
	TaskID         string                `json:"task_id"`
	RequestID      string                `json:"request_id"`
	IdempotencyKey string                `json:"idempotency_key"`
	LocalStatus    domain.TaskStatus     `json:"local_status"`
	ExternalStatus domain.ExternalStatus `json:"external_status"`
	ExternalRun    int                   `json:"external_run"`
	CurrentRun     int                   `json:"current_run"`
	Reconciled     bool                  `json:"reconciled"`
	ConflictID     string                `json:"conflict_id,omitempty"`
	Replay         bool                  `json:"replay,omitempty"`
	Snapshots      []domain.Snapshot     `json:"snapshots,omitempty"`
}

func (h *Handler) taskView(version string, task domain.Task, replay bool) taskView {
	view := taskView{
		Version:        version,
		TaskID:         task.TaskID,
		RequestID:      task.RequestID,
		IdempotencyKey: task.IdempotencyKey,
		LocalStatus:    task.Status,
		CurrentRun:     task.CurrentRun,
		Reconciled:     task.Reconciled,
		ConflictID:     task.ConflictID,
		Replay:         replay,
	}
	if rec, err := h.svc.LookupExternal(task.RequestID, task.IdempotencyKey); err == nil {
		view.ExternalStatus = rec.Status
		view.ExternalRun = rec.Run
	} else {
		view.ExternalStatus = domain.ExtPending
	}
	// v2 才返回历史快照；v1 仅返回当前状态并列视图。
	if version == "v2" {
		view.Snapshots = append([]domain.Snapshot(nil), task.Snapshots...)
	}
	return view
}

func (h *Handler) listConflicts(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		records, err := h.svc.ListConflicts(version)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": version, "conflicts": records})
	}
}

func (h *Handler) listCompensations(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		records, err := h.svc.ListCompensations(version)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": version, "compensations": records})
	}
}

// callback 是外部 mock 投递回包的内部端点。
func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	var event domain.CallbackEvent
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
		writeError(w, http.StatusBadRequest, "invalid callback body")
		return
	}
	if err := h.svc.HandleCallback(r.Context(), event); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorBody{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
