package replan

import (
	"context"
	"fmt"
)

// ResultSubmission is an asynchronous tool result callback.
type ResultSubmission struct {
	StepID      string `json:"step_id"`
	PlanVersion string `json:"plan_version"`
	Output      string `json:"output"`
	OK          *bool  `json:"ok,omitempty"`
	Error       string `json:"error,omitempty"`
	Operator    string `json:"operator,omitempty"`
}

func (e *Engine) addEvidence(runID, kind, stepID, version, reason string, payload any) Evidence {
	ev := Evidence{
		ID: e.Store.NextID("ev"), RunID: runID, Kind: kind, StepID: stepID,
		PlanVersion: version, Disposition: "evidence_only", Reason: reason,
		Payload: payload, CreatedAt: e.clock(),
	}
	_ = e.Store.AddEvidence(ev)
	return ev
}

func (e *Engine) findSideEffect(runID, seID string) *SideEffect {
	if seID == "" {
		return nil
	}
	for _, se := range e.Store.SideEffectsFor(runID) {
		if se.ID == seID {
			cp := se
			return &cp
		}
	}
	return nil
}

func (e *Engine) markSideEffectLocked(runID, seID, status, detail string) {
	se := e.findSideEffect(runID, seID)
	if se == nil {
		return
	}
	se.Status = status
	se.UpdatedAt = e.clock()
	if detail != "" {
		se.Detail = detail
	}
	_ = e.Store.UpdateSideEffect(*se)
}

// pendingRollbackLocked finds the rollback point that still needs settlement
// for a step. Caller holds c.mu (or no coord lock requirement for store).
func (e *Engine) pendingRollbackLocked(runID, stepID, rbID string) *RollbackPoint {
	all := e.Store.RollbacksFor(runID)
	if rbID != "" {
		for i := range all {
			if all[i].ID == rbID && (all[i].Status == "pending" || all[i].Status == "blocked_permission") {
				rb := all[i]
				return &rb
			}
		}
	}
	var latest *RollbackPoint
	for i := range all {
		rb := all[i]
		if rb.StepID != stepID {
			continue
		}
		if rb.Status != "pending" && rb.Status != "blocked_permission" {
			continue
		}
		rbCopy := rb
		latest = &rbCopy
	}
	return latest
}

// compensateLocked performs the inverse side effect for a rollback point,
// updates the ledger and checkpoint. Caller holds c.mu.
func (e *Engine) compensateLocked(c *runCoord, runID string, rb RollbackPoint, operator string) (RollbackPoint, error) {
	if rb.Status == "compensated" {
		return rb, nil
	}
	if !e.Authz.Allowed(rb.Scope) {
		rb.Status = "blocked_permission"
		rb.Reason = fmt.Sprintf("补偿权限 %s 当前未授予，回退点 %s 挂起；授权后可重试", rb.Scope, rb.ID)
		_ = e.Store.UpdateRollback(rb)
		return rb, fmt.Errorf("%w: scope %s", ErrPermission, rb.Scope)
	}
	se := e.findSideEffect(runID, rb.SideEffectID)
	if se == nil {
		se = &SideEffect{
			ID: rb.SideEffectID, RunID: runID, StepID: rb.StepID, PlanVersion: rb.PlanVersion,
			Kind: StepWrite, Scope: rb.Scope, Targets: append([]string(nil), rb.Targets...),
			Target: firstTarget(rb.Targets), Status: "applied",
		}
	}
	if comp, ok := e.GW.(Compensator); ok {
		if err := comp.Compensate(context.Background(), *se); err != nil {
			rb.Status = "failed"
			rb.Reason = "补偿调用失败: " + err.Error()
			_ = e.Store.UpdateRollback(rb)
			return rb, err
		}
	}
	now := e.clock()
	rb.Status = "compensated"
	rb.CompensatedAt = &now
	if operator != "" {
		rb.Operator = operator
	}
	if err := e.Store.UpdateRollback(rb); err != nil {
		return rb, err
	}
	se.Status = "compensated"
	se.UpdatedAt = now
	_ = e.Store.UpdateSideEffect(*se)
	rec := c.cp.Nodes[rb.StepID]
	rec.State = NodeRevoked
	rec.Reason = "受影响副作用已补偿撤销（回退点 " + rb.ID + "）"
	rec.FinishedAt = &now
	c.cp.Nodes[rb.StepID] = rec
	e.appendEventLocked(c, rb.StepID, "compensated", "rollback "+rb.ID+" 已补偿", rb.PlanVersion)
	return rb, nil
}

// ApplyRollback retries compensation for a rollback point after permissions
// have been granted (or immediately when it is still pending).
func (e *Engine) ApplyRollback(runID, rbID, operator string) (*RollbackPoint, error) {
	if _, ok := e.Store.GetRun(runID); !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	var target RollbackPoint
	found := false
	for _, rb := range e.Store.RollbacksFor(runID) {
		if rb.ID == rbID {
			target, found = rb, true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: 回退点 %s", ErrNotFound, rbID)
	}
	c := e.coord(runID)
	c.mu.Lock()
	if err := e.loadCoordLocked(c, runID); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	updated, err := e.compensateLocked(c, runID, target, operator)
	if saveErr := e.saveCPLocked(c); saveErr != nil && err == nil {
		err = saveErr
	}
	c.mu.Unlock()
	if err != nil {
		return &updated, err
	}
	_ = e.Store.AppendAudit(AuditEntry{
		Operator: orDefault(operator, "human"), Action: "compensate_rollback", RunID: runID,
		Detail: "rollback=" + rbID + " step=" + target.StepID,
	})
	return &updated, nil
}

// SubmitResult ingests an asynchronous tool result. Any result tied to an
// old plan version, a revoked/retired step or a non-running record is stored
// as evidence only and returns ErrLateResult; it never mutates node state and
// never triggers a write.
func (e *Engine) SubmitResult(runID string, sub ResultSubmission) (Evidence, error) {
	if _, ok := e.Store.GetRun(runID); !ok {
		return Evidence{}, fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	c := e.coord(runID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := e.loadCoordLocked(c, runID); err != nil {
		return Evidence{}, err
	}
	current := c.plan
	step, inPlan := stepInPlan(current, sub.StepID)
	rec := c.cp.Nodes[sub.StepID]
	dec, hasDec := DecisionFor(c.recon, sub.StepID)
	ok := true
	if sub.OK != nil {
		ok = *sub.OK
	}

	staleVersion := sub.PlanVersion != "" && sub.PlanVersion != current.Version
	execStale := rec.ExecVersion != "" && sub.PlanVersion != "" && sub.PlanVersion != rec.ExecVersion
	rejected := hasDec && (dec.Action == ActionRevoke || dec.Action == ActionRetireEvidence || dec.Action == ActionLockConflict)

	if staleVersion || execStale || rejected || !inPlan || rec.State != NodeRunning {
		reason := "迟到/失效结果：只能作为证据，不能触发写入"
		switch {
		case staleVersion:
			reason = fmt.Sprintf("结果基于旧计划版本 %s，当前版本为 %s", sub.PlanVersion, current.Version)
		case execStale:
			reason = fmt.Sprintf("结果对应执行版本 %s，节点当前执行版本为 %s", sub.PlanVersion, rec.ExecVersion)
		case rejected:
			reason = "对账已决定撤销/退役/锁定冲突该步骤：" + dec.Reason
		case !inPlan:
			reason = "步骤 " + sub.StepID + " 不在当前计划 " + current.Version + " 中"
		case rec.State != NodeRunning:
			reason = fmt.Sprintf("节点状态为 %s，非运行中；重复或迟到结果不予入账", rec.State)
		}
		ev := e.addEvidence(runID, "late_result", sub.StepID, sub.PlanVersion, reason, sub)
		_ = e.Store.AppendAudit(AuditEntry{
			Operator: orDefault(sub.Operator, "agent"), Action: "late_result_evidence", RunID: runID,
			Detail: fmt.Sprintf("step=%s version=%s evidence=%s", sub.StepID, sub.PlanVersion, ev.ID),
		})
		return ev, fmt.Errorf("%w: %s", ErrLateResult, reason)
	}

	res := Result{StepID: sub.StepID, PlanVersion: current.Version, Output: sub.Output, OK: ok, Error: sub.Error}
	e.settleLocked(c, runID, step, Approval{StepID: sub.StepID, PlanVersion: current.Version}, res, nil)
	if err := e.saveCPLocked(c); err != nil {
		return Evidence{}, err
	}
	ev := Evidence{
		ID: e.Store.NextID("ev"), RunID: runID, Kind: "accepted_result", StepID: sub.StepID,
		PlanVersion: current.Version, Disposition: "accepted", Reason: "当前版本运行中结果，正常入账",
		Payload: sub, CreatedAt: e.clock(),
	}
	_ = e.Store.AddEvidence(ev)
	return ev, nil
}
