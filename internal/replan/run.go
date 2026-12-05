package replan

import (
	"context"
	"fmt"
	"sort"
)

// Run executes the current effective plan in dependency order. It cooperates
// with Revise: a revision swaps the effective plan and the loop restarts, so
// no step under the old plan is dispatched after reconciliation.
func (e *Engine) Run(ctx context.Context, runID, operator string) (*Checkpoint, error) {
	if _, ok := e.Store.GetRun(runID); !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	c := e.coord(runID)
	c.runMu.Lock()
	defer c.runMu.Unlock()
	c.mu.Lock()
	if err := e.loadCoordLocked(c, runID); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		plan := c.plan
		c.mu.Unlock()

		order, err := TopoOrder(plan.Steps)
		if err != nil {
			return nil, err
		}
		byID := map[string]Step{}
		for _, s := range plan.Steps {
			byID[s.ID] = s
		}

		restart := false
		for _, id := range order {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			c.mu.Lock()
			// A revision landed while the previous dispatch was in flight:
			// restart against the new plan before dispatching more steps.
			if c.plan.Version != plan.Version {
				c.mu.Unlock()
				restart = true
				break
			}
			step := byID[id]
			rec := c.cp.Nodes[id]
			dec, hasDec := DecisionFor(c.recon, id)
			if e.stepDoneUnderCurrent(rec, dec, hasDec, plan) {
				c.mu.Unlock()
				continue
			}
			if !depsReady(step, c.cp) {
				if rec.State == NodePending || rec.State == "" {
					rec.State = NodeBlocked
					rec.Reason = "依赖未完成或已撤销，等待对账后的依赖顺序"
					c.cp.Nodes[id] = rec
					e.appendEventLocked(c, id, "blocked", rec.Reason, plan.Version)
					_ = e.saveCPLocked(c)
				}
				c.mu.Unlock()
				continue
			}
			// Live permission re-check immediately before dispatch.
			if !e.Authz.Allowed(step.Scope) {
				rec = c.cp.Nodes[id]
				rec.State = NodeBlocked
				rec.Reason = fmt.Sprintf("执行前权限复检失败：scope %s 当前未授予", step.Scope)
				c.cp.Nodes[id] = rec
				e.appendEventLocked(c, id, "blocked", rec.Reason, plan.Version)
				_ = e.saveCPLocked(c)
				c.mu.Unlock()
				continue
			}
			// Settle a pending rollback of this step's old effect before the
			// new definition is allowed to run.
			if hasDec && dec.Action == ActionRevoke {
				if rb := e.pendingRollbackLocked(runID, id, dec.RollbackID); rb != nil {
					if _, err := e.compensateLocked(c, runID, *rb, operator); err != nil {
						_ = e.saveCPLocked(c)
						c.mu.Unlock()
						continue
					}
				}
			}
			now := e.clock()
			rec = c.cp.Nodes[id]
			rec.State = NodeRunning
			rec.ExecVersion = plan.Version
			rec.Attempts++
			rec.Reason = ""
			rec.StartedAt = &now
			rec.FinishedAt = nil
			var seID string
			if step.Kind == StepWrite {
				se := SideEffect{
					ID: e.Store.NextID("se"), RunID: runID, StepID: id, PlanVersion: plan.Version,
					Tool: step.Tool, Kind: StepWrite, Scope: step.Scope,
					Target: firstTarget(step.Targets), Targets: append([]string(nil), step.Targets...),
					Action: "apply", Status: "in_flight", CreatedAt: now, UpdatedAt: now,
				}
				_ = e.Store.AddSideEffect(se)
				seID = se.ID
				rec.SideEffectID = seID
			}
			c.cp.Nodes[id] = rec
			appr := Approval{
				ID: e.Store.NextID("appr"), RunID: runID, StepID: id, PlanVersion: plan.Version,
				Kind: step.Kind, Scope: step.Scope, IssuedAt: now,
			}
			e.appendEventLocked(c, id, "dispatched",
				fmt.Sprintf("approval %s tool=%s scope=%s", appr.ID, step.Tool, step.Scope), plan.Version)
			if err := e.saveCPLocked(c); err != nil {
				c.mu.Unlock()
				return nil, err
			}
			c.mu.Unlock()

			res, derr := e.GW.Dispatch(ctx, appr, step)

			c.mu.Lock()
			e.settleLocked(c, runID, step, appr, res, derr)
			if err := e.saveCPLocked(c); err != nil {
				c.mu.Unlock()
				return nil, err
			}
			c.mu.Unlock()
		}

		c.mu.Lock()
		if !restart {
			for _, s := range plan.Steps {
				rec := c.cp.Nodes[s.ID]
				if rec.State != NodePending && rec.State != "" {
					continue
				}
				if !depsReady(s, c.cp) {
					rec.State = NodeBlocked
					rec.Reason = "依赖未完成"
					c.cp.Nodes[s.ID] = rec
					e.appendEventLocked(c, s.ID, "blocked", rec.Reason, plan.Version)
				}
			}
		}
		versionChanged := c.plan.Version != plan.Version
		cpOut := c.cp
		c.mu.Unlock()
		_ = e.Store.SaveCheckpoint(cpOut)

		if restart || versionChanged {
			continue
		}
		state := deriveRunState(plan, cpOut)
		if run, ok := e.Store.GetRun(runID); ok {
			run.State = state
			run.UpdatedAt = e.clock()
			_ = e.Store.PutRun(run)
		}
		return &cpOut, nil
	}
}

// settleLocked applies a dispatch result under the current reconciliation.
// A result belonging to a revoked old version is evidence only and never
// transitions the node to done or triggers downstream writes. Caller holds
// c.mu.
func (e *Engine) settleLocked(c *runCoord, runID string, step Step, appr Approval, res Result, derr error) {
	now := e.clock()
	rec := c.cp.Nodes[step.ID]
	if derr != nil {
		rec.State = NodeBlocked
		rec.Reason = "网关派发失败: " + derr.Error()
		rec.FinishedAt = &now
		c.cp.Nodes[step.ID] = rec
		e.appendEventLocked(c, step.ID, "blocked", rec.Reason, appr.PlanVersion)
		e.markSideEffectLocked(runID, rec.SideEffectID, "failed", derr.Error())
		return
	}
	if step.Kind == StepWrite && rec.SideEffectID != "" {
		e.markSideEffectLocked(runID, rec.SideEffectID, "applied", res.Output)
	}
	dec, hasDec := DecisionFor(c.recon, step.ID)
	// Reconciliation verdicts describe the OLD version's execution. A fresh
	// dispatch under the new plan (same stable step id after reread/replan)
	// must be accepted normally; only results whose plan version matches the
	// reconciled-from version are quarantined.
	oldVersionResult := c.recon != nil && appr.PlanVersion != "" && appr.PlanVersion == c.recon.FromVersion

	if hasDec && oldVersionResult && dec.Action == ActionRevoke {
		e.addEvidence(runID, "inflight_old_result", step.ID, appr.PlanVersion,
			"对账决定撤销该旧版本在途副作用，其迟到/完成结果只能作为证据", res)
		if rb := e.pendingRollbackLocked(runID, step.ID, dec.RollbackID); rb != nil {
			_, _ = e.compensateLocked(c, runID, *rb, "")
		}
		rec = c.cp.Nodes[step.ID]
		if rec.State != NodeRevoked {
			rec.State = NodeRevoked
			rec.Reason = "版本对账撤销受影响步骤：" + dec.Reason
			rec.FinishedAt = &now
			c.cp.Nodes[step.ID] = rec
			e.appendEventLocked(c, step.ID, "revoked", rec.Reason, appr.PlanVersion)
		}
		return
	}
	if hasDec && oldVersionResult && dec.Action == ActionReread && step.Kind == StepRead {
		if res.OK {
			e.addEvidence(runID, "superseded_read", step.ID, appr.PlanVersion,
				"读取定义已变更，旧读取结果保留为证据", res.Output)
		}
		rec.State = NodePending
		rec.Output = ""
		rec.ExecVersion = ""
		rec.StartedAt = nil
		rec.FinishedAt = nil
		rec.Reason = "旧读取结果留证，按新定义重读"
		c.cp.Nodes[step.ID] = rec
		e.appendEventLocked(c, step.ID, "superseded", "旧版本读取结果转证据，等待重读", appr.PlanVersion)
		return
	}
	if hasDec && oldVersionResult && dec.Action == ActionRetireEvidence && step.Kind == StepRead {
		rec.State = NodeRetired
		rec.Output = res.Output
		rec.FinishedAt = &now
		rec.Reason = "步骤已移出新计划，读取结果保留为证据"
		c.cp.Nodes[step.ID] = rec
		e.appendEventLocked(c, step.ID, "retired", rec.Reason, appr.PlanVersion)
		return
	}
	if !res.OK {
		rec.State = NodeBlocked
		rec.Reason = "工具返回失败: " + res.Error
		rec.FinishedAt = &now
		c.cp.Nodes[step.ID] = rec
		e.appendEventLocked(c, step.ID, "blocked", rec.Reason, appr.PlanVersion)
		return
	}
	rec.State = NodeDone
	rec.Output = res.Output
	rec.FinishedAt = &now
	rec.Reason = ""
	c.cp.Nodes[step.ID] = rec
	e.appendEventLocked(c, step.ID, "completed", "output="+truncateForLog(res.Output, 120), appr.PlanVersion)
}

func truncateForLog(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// stepDoneUnderCurrent decides whether a record can be skipped for the plan
// currently loaded.
func (e *Engine) stepDoneUnderCurrent(rec NodeRecord, dec Decision, hasDec bool, plan Plan) bool {
	switch rec.State {
	case NodeDone, NodePreserved:
		if !hasDec {
			return true
		}
		switch dec.Action {
		case ActionPreserve, ActionKeep, ActionLockKeep:
			return true
		default:
			return false
		}
	case NodeRevoked:
		_, ok := stepInPlan(plan, rec.StepID)
		return !ok
	case NodeCancelled, NodeRetired, NodeRunning:
		return true
	case NodeBlocked:
		return false
	default:
		return false
	}
}

func depsReady(step Step, cp Checkpoint) bool {
	for _, dep := range step.DependsOn {
		rec := cp.Nodes[dep]
		if rec.State != NodeDone && rec.State != NodePreserved {
			return false
		}
	}
	return true
}

func firstTarget(targets []string) string {
	if len(targets) > 0 {
		return targets[0]
	}
	return ""
}

func deriveRunState(plan Plan, cp Checkpoint) RunState {
	for _, s := range plan.Steps {
		switch cp.Nodes[s.ID].State {
		case NodeBlocked, NodeRunning, NodePending, "":
			return RunBlocked
		}
	}
	return RunCompleted
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}
