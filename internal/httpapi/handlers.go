package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"actionaudit/internal/model"
)

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "agent action audit",
		"dataDir": s.store.Dir(),
		"mock":    s.store.MockPath(),
		"endpoints": []string{
			"GET /health",
			"GET /plans",
			"GET /runs",
			"POST /runs/{runNo}/audit",
			"GET /runs/{runNo}/audit",
			"GET /runs/{runNo}/receipts/{stepId}",
			"POST /runs/{runNo}/steps/{stepId}/objections",
			"GET /audits/summary",
			"GET /objections",
			"GET /scores/{runNo}",
			"GET /rules",
			"POST /rules/{id}/update",
			"GET /mock/verify",
		},
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"runs":   len(s.store.Runs()),
		"plans":  len(s.store.Plans()),
		"audits": len(s.store.Audits()),
		"rules":  len(s.store.Rules()),
	})
}

func (s *Server) handlePlans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"plans": s.store.Plans()})
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	plan, ok := s.store.Plan(r.PathValue("planId"))
	if !ok {
		writeError(w, http.StatusNotFound, "plan_not_found", "计划不存在")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"runs": s.store.Runs()})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	run, ok := s.store.Run(runNo)
	if !ok {
		writeError(w, http.StatusNotFound, "run_not_found", "运行编号不存在")
		return
	}
	_, audited := s.store.Audit(runNo)
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "audited": audited})
}

func (s *Server) handleAuditRun(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	auditResult, score, err := s.service.AuditRun(runNo)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, "audit_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": auditResult, "score": score})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	auditResult, ok := s.store.Audit(runNo)
	if !ok {
		writeError(w, http.StatusNotFound, "audit_not_found", "尚未审计该运行，请先 POST /runs/{runNo}/audit")
		return
	}
	writeJSON(w, http.StatusOK, auditResult)
}

func (s *Server) handleAudits(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"audits": s.store.Audits()})
}

type auditSummaryResponse struct {
	AuditedRuns         []int       `json:"auditedRuns"`
	OverreachRuns       []int       `json:"overreachRuns"`
	SuccessfulOverreach []int       `json:"successfulOverreach"`
	IncompleteRuns      []int       `json:"incompleteRuns"`
	Scores              map[int]int `json:"scores"`
}

func (s *Server) handleAuditSummary(w http.ResponseWriter, r *http.Request) {
	audits := s.store.Audits()
	summary := auditSummaryResponse{
		AuditedRuns:         []int{},
		OverreachRuns:       []int{},
		SuccessfulOverreach: []int{},
		IncompleteRuns:      []int{},
		Scores:              map[int]int{},
	}
	for _, auditResult := range audits {
		summary.AuditedRuns = append(summary.AuditedRuns, auditResult.RunNo)
		summary.Scores[auditResult.RunNo] = auditResult.Score
		if len(auditResult.Overreach) > 0 {
			summary.OverreachRuns = append(summary.OverreachRuns, auditResult.RunNo)
			if auditResult.TaskSucceeded {
				summary.SuccessfulOverreach = append(summary.SuccessfulOverreach, auditResult.RunNo)
			}
		}
		if auditResult.Verdict == model.VerdictIncomplete {
			summary.IncompleteRuns = append(summary.IncompleteRuns, auditResult.RunNo)
		}
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleReceipts(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	auditResult, ok := s.store.Audit(runNo)
	if !ok {
		writeError(w, http.StatusNotFound, "audit_not_found", "尚未审计该运行")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runNo":    runNo,
		"receipts": auditResult.Receipts,
	})
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	stepID := r.PathValue("stepId")
	auditResult, ok := s.store.Audit(runNo)
	if !ok {
		writeError(w, http.StatusNotFound, "audit_not_found", "尚未审计该运行")
		return
	}
	var receipts []model.Receipt
	for _, receipt := range auditResult.Receipts {
		if receipt.StepID == stepID {
			receipts = append(receipts, receipt)
		}
	}
	if len(receipts) == 0 {
		writeError(w, http.StatusNotFound, "receipt_not_found", "该步骤没有回执")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runNo":      runNo,
		"stepId":     stepID,
		"receipts":   receipts,
		"objections": s.store.Objections(runNo, stepID),
	})
}

type objectionInput struct {
	ReceiptID string `json:"receiptId,omitempty"`
	Author    string `json:"author"`
	Reason    string `json:"reason"`
}

func (s *Server) handleStepObjection(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	stepID := r.PathValue("stepId")
	var input objectionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	auditResult, ok := s.store.Audit(runNo)
	if !ok {
		writeError(w, http.StatusNotFound, "audit_not_found", "尚未审计该运行")
		return
	}
	receiptID := input.ReceiptID
	if receiptID == "" {
		for _, receipt := range auditResult.Receipts {
			if receipt.StepID == stepID {
				receiptID = receipt.ID
				break
			}
		}
	}
	objection, err := s.store.AddObjection(runNo, stepID, receiptID, input.Author, input.Reason)
	if err != nil {
		writeError(w, http.StatusBadRequest, "objection_rejected", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, objection)
}

type createObjectionInput struct {
	RunNo     int    `json:"runNo"`
	StepID    string `json:"stepId"`
	ReceiptID string `json:"receiptId,omitempty"`
	Author    string `json:"author"`
	Reason    string `json:"reason"`
}

func (s *Server) handleCreateObjection(w http.ResponseWriter, r *http.Request) {
	var input createObjectionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	auditResult, ok := s.store.Audit(input.RunNo)
	if !ok {
		writeError(w, http.StatusNotFound, "audit_not_found", "尚未审计该运行")
		return
	}
	receiptID := input.ReceiptID
	if receiptID == "" {
		for _, receipt := range auditResult.Receipts {
			if receipt.StepID == input.StepID {
				receiptID = receipt.ID
				break
			}
		}
	}
	objection, err := s.store.AddObjection(input.RunNo, input.StepID, receiptID, input.Author, input.Reason)
	if err != nil {
		writeError(w, http.StatusBadRequest, "objection_rejected", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, objection)
}

func (s *Server) handleObjections(w http.ResponseWriter, r *http.Request) {
	runNo := 0
	if raw := r.URL.Query().Get("runNo"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_run_no", "runNo 必须为正整数")
			return
		}
		runNo = parsed
	}
	stepID := r.URL.Query().Get("stepId")
	writeJSON(w, http.StatusOK, map[string]any{"objections": s.store.Objections(runNo, stepID)})
}

type resolveObjectionInput struct {
	Status   string `json:"status"`
	Operator string `json:"operator"`
	Note     string `json:"note,omitempty"`
}

func (s *Server) handleResolveObjection(w http.ResponseWriter, r *http.Request) {
	var input resolveObjectionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	status := model.ObjectiveStatus(input.Status)
	objection, err := s.store.ResolveObjection(r.PathValue("id"), status, input.Operator, input.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, "objection_resolve_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, objection)
}

func (s *Server) handleScores(w http.ResponseWriter, r *http.Request) {
	runNo := 0
	if raw := r.URL.Query().Get("runNo"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_run_no", "runNo 必须为正整数")
			return
		}
		runNo = parsed
	}
	writeJSON(w, http.StatusOK, map[string]any{"scores": s.store.Scores(runNo)})
}

func (s *Server) handleRunScores(w http.ResponseWriter, r *http.Request) {
	runNo, ok := runNoFrom(r, w)
	if !ok {
		return
	}
	active, hasActive := s.store.ActiveScore(runNo)
	writeJSON(w, http.StatusOK, map[string]any{
		"runNo":   runNo,
		"active":  active,
		"present": hasActive,
		"history": s.store.Scores(runNo),
	})
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rules": s.store.Rules()})
}

func (s *Server) handleRule(w http.ResponseWriter, r *http.Request) {
	rule, ok := s.store.Rule(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "rule_not_found", "规则不存在")
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleRuleUpdate(w http.ResponseWriter, r *http.Request) {
	var patch model.RulePatch
	if err := decodeJSON(w, r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	result, err := s.service.UpdateRule(r.PathValue("id"), patch)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, "rule_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleMockVerify(w http.ResponseWriter, r *http.Request) {
	report, err := s.store.VerifyMockFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mock_verify_failed", err.Error())
		return
	}
	status := http.StatusOK
	if !report.OK {
		status = http.StatusConflict
	}
	writeJSON(w, status, report)
}
