package api

import (
	"errors"
	"net/http"

	"budgetguard/internal/budget"
)

type createTaskRequest struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Budget budget.Limits `json:"budget"`
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	t, err := s.guard.CreateTask(budget.CreateTaskInput{
		ID: req.ID, Name: req.Name, Limits: req.Budget,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.guard.ListTasks()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "count": len(tasks)})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	t, err := s.guard.GetTask(r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

type createSubtaskRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateSubtask(w http.ResponseWriter, r *http.Request) {
	var req createSubtaskRequest
	if r.Body != nil {
		_ = decodeJSON(w, r, &req)
	}
	t, st, err := s.guard.CreateSubtask(r.PathValue("id"), req.Name)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": t, "subtask": st})
}

type invokeRequest struct {
	Tool      string         `json:"tool"`
	RequestID string         `json:"requestId"`
	Args      map[string]any `json:"args"`
	WaiverID  string         `json:"waiverId"`
}

func (s *Server) handleInvoke(w http.ResponseWriter, r *http.Request) {
	var req invokeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	if req.Tool == "" {
		writeError(w, http.StatusBadRequest, budget.CodeBadRequest, "缺少 tool 字段")
		return
	}
	outcome, err := s.guard.Invoke(r.Context(), r.PathValue("id"), budget.InvokeInput{
		SubtaskID: r.PathValue("sid"),
		Tool:      req.Tool,
		RequestID: req.RequestID,
		Args:      req.Args,
		WaiverID:  req.WaiverID,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if !outcome.Allowed {
		// 预算/状态策略拒绝是业务裁决：403 + 完整校验记录（含剩余额度与暂停入口）。
		writeJSON(w, http.StatusForbidden, outcome)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

type reportRequest struct {
	RequestID        string `json:"requestId"`
	PromptTokens     int64  `json:"promptTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	DurationMS       int64  `json:"durationMs"`
	Note             string `json:"note"`
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	var req reportRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	cb, t, err := s.guard.ReportUsage(r.PathValue("id"), budget.ReportUsageInput{
		SubtaskID:        r.PathValue("sid"),
		RequestID:        req.RequestID,
		PromptTokens:     req.PromptTokens,
		CompletionTokens: req.CompletionTokens,
		DurationMS:       req.DurationMS,
		Note:             req.Note,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"callback": cb, "task": t})
}

type reasonRequest struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	req := reasonRequest{}
	_ = decodeJSON(w, r, &req)
	if req.Reason == "" {
		req.Reason = req.Note
	}
	t, err := s.guard.PauseTask(r.PathValue("id"), req.Reason)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	req := reasonRequest{}
	_ = decodeJSON(w, r, &req)
	t, err := s.guard.ResumeTask(r.PathValue("id"), req.Reason)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleFinalize(w http.ResponseWriter, r *http.Request) {
	req := reasonRequest{}
	_ = decodeJSON(w, r, &req)
	t, err := s.guard.FinalizeTask(r.PathValue("id"), req.Reason)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

type topupRequest struct {
	ExpectedVersion int64         `json:"expectedVersion"`
	Add             budget.Limits `json:"add"`
	Approver        string        `json:"approver"`
	Reason          string        `json:"reason"`
}

func (s *Server) handleTopUp(w http.ResponseWriter, r *http.Request) {
	var req topupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	t, appr, err := s.guard.TopUp(r.PathValue("id"), budget.TopUpInput{
		ExpectedVersion: req.ExpectedVersion,
		Add:             req.Add,
		Approver:        req.Approver,
		Reason:          req.Reason,
	})
	if err != nil {
		var ae *budget.APIError
		if errors.As(err, &ae) {
			writeJSON(w, ae.Status, map[string]any{"error": ae, "approval": appr})
			return
		}
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": t, "approval": appr})
}

type releaseRequest struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	OverrunID       int64  `json:"overrunId"`
	Approver        string `json:"approver"`
	Reason          string `json:"reason"`
}

func (s *Server) handleRelease(w http.ResponseWriter, r *http.Request) {
	var req releaseRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	t, appr, waiver, err := s.guard.Release(r.PathValue("id"), budget.ReleaseInput{
		ExpectedVersion: req.ExpectedVersion,
		OverrunID:       req.OverrunID,
		Approver:        req.Approver,
		Reason:          req.Reason,
	})
	if err != nil {
		var ae *budget.APIError
		if errors.As(err, &ae) {
			writeJSON(w, ae.Status, map[string]any{"error": ae, "approval": appr, "waiver": waiver})
			return
		}
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": t, "approval": appr, "waiver": waiver})
}

func (s *Server) handleRecords(w http.ResponseWriter, r *http.Request) {
	t, err := s.guard.GetTask(r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "all"
	}
	resp := map[string]any{"taskId": t.ID, "version": t.Version}
	switch kind {
	case "checks":
		resp["checks"] = t.Checks
		resp["checkCount"] = len(t.Checks)
	case "callbacks":
		resp["callbacks"] = t.Callbacks
		resp["callbackCount"] = len(t.Callbacks)
	case "all":
		resp["checks"] = t.Checks
		resp["callbacks"] = t.Callbacks
		resp["checkCount"] = len(t.Checks)
		resp["callbackCount"] = len(t.Callbacks)
	default:
		writeError(w, http.StatusBadRequest, budget.CodeBadRequest, "kind 仅支持 all/checks/callbacks")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
