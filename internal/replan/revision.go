package replan

import (
	"fmt"
)

// ReviseRequest carries the user's modified goal and the replacement plan.
type ReviseRequest struct {
	GoalText string `json:"goal_text"`
	GoalID   string `json:"goal_id"`
	Operator string `json:"operator"`
	Plan     *Plan  `json:"plan"`
}

// Revise compares the current plan with the replacement version, runs
// reconciliation, persists the deduplicated JSON snapshot and applies the
// selective checkpoint transitions. The running executor cooperates via the
// per-run coord: it restarts against the new plan at the next boundary, and
// in-flight side effects are settled according to the reconciliation verdict.
func (e *Engine) Revise(runID string, req ReviseRequest) (*Snapshot, error) {
	if _, ok := e.Store.GetRun(runID); !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	if req.Plan == nil {
		return nil, fmt.Errorf("%w: revise 必须携带新计划 plan", ErrBadRequest)
	}
	c := e.coord(runID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := e.loadCoordLocked(c, runID); err != nil {
		return nil, err
	}
	old := c.plan

	np := *req.Plan
	np.RunID = runID
	np.ID = e.Store.NextID("plan")
	np.Revision = old.Revision + 1
	if np.Version == "" {
		np.Version = fmt.Sprintf("v%d.0.0", np.Revision)
	}
	if np.CreatedAt.IsZero() {
		np.CreatedAt = e.clock()
	}
	np.CreatedBy = orDefault(req.Operator, "human")
	if req.GoalText != "" {
		np.Goal.Text = req.GoalText
	}
	if np.Goal.Text == "" {
		np.Goal.Text = old.Goal.Text
	}
	np.Goal.ID = orDefault(req.GoalID, old.Goal.ID)
	np.Goal.Revision = old.Goal.Revision + 1
	np.Goal.UpdatedBy = orDefault(req.Operator, "human")
	np.Goal.UpdatedAt = e.clock()
	if err := ValidatePlan(&np); err != nil {
		return nil, err
	}
	if err := e.Store.PutPlan(np); err != nil {
		return nil, err
	}

	locks := e.collectLocksLocked(runID, &old, &np)
	recon := Reconcile(&old, &np, &c.cp, locks, e.Authz, e.clock())

	snap := recon.Snapshot
	snap.RunID = runID
	snap.ID = e.Store.NextID("snap")
	operator := orDefault(req.Operator, "human")
	for i := range recon.NewRollbacks {
		rb := &recon.NewRollbacks[i]
		rb.RunID = runID
		rb.ID = e.Store.NextID("rb")
		rb.SnapshotID = snap.ID
		rb.Operator = operator
		for j := range snap.Decisions {
			d := &snap.Decisions[j]
			if d.StepID == rb.StepID && d.Action == ActionRevoke && d.RollbackID == "" {
				d.RollbackID = rb.ID
			}
		}
	}
	for i := range snap.Blockers {
		if snap.Blockers[i].Kind != "permission" {
			continue
		}
		for _, d := range snap.Decisions {
			if d.StepID == snap.Blockers[i].StepID && d.RollbackID != "" {
				snap.Blockers[i].RollbackID = d.RollbackID
			}
		}
	}

	// Persist the new rollback points first (pending), then settle the ones
	// whose side effect is already applied; in-flight ones are settled by the
	// Run loop when the gateway returns.
	for i := range recon.NewRollbacks {
		if err := e.Store.AddRollback(recon.NewRollbacks[i]); err != nil {
			return nil, err
		}
	}
	for i := range recon.NewRollbacks {
		rb := recon.NewRollbacks[i]
		se := e.findSideEffect(runID, rb.SideEffectID)
		if se != nil && se.Status == "in_flight" {
			continue
		}
		updated, _ := e.compensateLocked(c, runID, rb, operator)
		recon.NewRollbacks[i] = updated
	}

	// Feed the raw merged collections into the snapshot builder; DedupSnapshot
	// collapses repeated rollback copies / lock records and records the counts.
	snap.RollbackPoints = append(e.Store.RollbacksFor(runID), recon.NewRollbacks...)
	snap.Locks = locks
	snap = DedupSnapshot(snap)
	if err := e.Store.AddSnapshot(snap); err != nil {
		return nil, err
	}

	e.captureRevisionEvidenceLocked(runID, c, &old, &snap)
	e.applyRevisionTransitionsLocked(c, snap)

	c.plan = np
	c.recon = &snap
	e.appendEventLocked(c, "", "plan_revised",
		fmt.Sprintf("计划版本 %s -> %s：变更 %d，决策 %d，快照 %s，状态 %s",
			old.Version, np.Version, len(snap.Changes), len(snap.Decisions), snap.ID, snap.Status),
		np.Version)
	if err := e.saveCPLocked(c); err != nil {
		return nil, err
	}
	if run, ok := e.Store.GetRun(runID); ok {
		run.CurrentVersion = np.Version
		run.CurrentPlanID = np.ID
		run.State = RunRunning
		run.UpdatedAt = e.clock()
		_ = e.Store.PutRun(run)
	}
	_ = e.Store.AppendAudit(AuditEntry{
		Operator: operator, Action: "revise_plan", RunID: runID,
		Detail: fmt.Sprintf("%s -> %s snapshot=%s status=%s", old.Version, np.Version, snap.ID, snap.Status),
	})
	return &snap, nil
}

// collectLocksLocked merges explicit manual locks with Locked flags carried
// by plan steps; duplicates per step are resolved later by DedupLocks.
func (e *Engine) collectLocksLocked(runID string, oldPlan, newPlan *Plan) []Lock {
	locks := e.Store.LocksFor(runID)
	have := map[string]bool{}
	for _, l := range locks {
		if l.Active {
			have[l.StepID] = true
		}
	}
	now := e.clock()
	for _, p := range []*Plan{oldPlan, newPlan} {
		for _, s := range p.Steps {
			if !s.Locked || have[s.ID] {
				continue
			}
			locks = append(locks, Lock{
				ID: "plan-lock-" + runID + "-" + s.ID, RunID: runID, StepID: s.ID,
				Reason: orDefault(s.LockReason, "计划中声明的人工锁定"), LockedBy: "plan",
				Active: true, CreatedAt: now,
			})
			have[s.ID] = true
		}
	}
	return locks
}

// captureRevisionEvidenceLocked preserves old outputs that must survive as
// evidence after selective invalidation.
func (e *Engine) captureRevisionEvidenceLocked(runID string, c *runCoord, oldPlan *Plan, snap *Snapshot) {
	for _, d := range snap.Decisions {
		rec := c.cp.Nodes[d.StepID]
		if rec.Output == "" {
			continue
		}
		switch d.Action {
		case ActionReread, ActionRetireEvidence, ActionRevoke:
			e.addEvidence(runID, "reconciliation_capture", d.StepID, oldPlan.Version,
				"版本对账保留的旧结果证据（动作 "+string(d.Action)+"）",
				map[string]any{"output": rec.Output, "exec_version": rec.ExecVersion, "decision": d.Action})
		}
	}
}

// applyRevisionTransitionsLocked updates checkpoint states for steps that are
// not currently in flight. Running records are settled by Run after the
// gateway returns using the snapshot decision.
func (e *Engine) applyRevisionTransitionsLocked(c *runCoord, snap Snapshot) {
	now := e.clock()
	for _, d := range snap.Decisions {
		rec := c.cp.Nodes[d.StepID]
		switch d.Action {
		case ActionPreserve:
			if rec.State == NodeDone {
				rec.State = NodePreserved
				rec.Reason = "版本对账保留已完成读取"
				c.cp.Nodes[d.StepID] = rec
				e.appendEventLocked(c, d.StepID, "preserved", "已完成读取跨版本保留："+d.Reason, snap.ToVersion)
			}
		case ActionReread:
			if rec.State == NodeDone || rec.State == NodePreserved {
				rec.State = NodePending
				rec.Output = ""
				rec.ExecVersion = ""
				rec.StartedAt = nil
				rec.FinishedAt = nil
				rec.Reason = "定义变更，旧结果留证后按新版本重读"
				c.cp.Nodes[d.StepID] = rec
				e.appendEventLocked(c, d.StepID, "reread_scheduled", rec.Reason, snap.ToVersion)
			}
		case ActionRetireEvidence:
			if rec.State == NodeDone || rec.State == NodePreserved {
				rec.State = NodeRetired
				rec.Reason = "步骤移出新计划，读取结果留证"
				rec.FinishedAt = &now
				c.cp.Nodes[d.StepID] = rec
				e.appendEventLocked(c, d.StepID, "retired", rec.Reason, snap.ToVersion)
			}
		case ActionCancel:
			if rec.State == NodePending || rec.State == "" || rec.State == NodeBlocked {
				rec.State = NodeCancelled
				rec.Reason = d.Reason
				rec.FinishedAt = &now
				c.cp.Nodes[d.StepID] = rec
				e.appendEventLocked(c, d.StepID, "cancelled", d.Reason, snap.ToVersion)
			}
		case ActionLockConflict:
			rec.Reason = "人工锁定冲突，等待人工裁决：" + d.Reason
			c.cp.Nodes[d.StepID] = rec
			e.appendEventLocked(c, d.StepID, "lock_conflict", d.Reason, snap.ToVersion)
		}
	}
}
