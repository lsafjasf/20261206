package replan

import (
	"fmt"
	"time"
)

// Reconciliation is the pure result of comparing two plan versions against
// the current checkpoint, locks and live permissions. NewRollbacks are
// rollback points that still need ids and persistence by the engine.
type Reconciliation struct {
	Snapshot     Snapshot
	NewRollbacks []RollbackPoint
}

// Reconcile computes the selective revocation decision set. It never mutates
// the store or the checkpoint; the engine applies the returned decisions.
func Reconcile(oldPlan, newPlan *Plan, cp *Checkpoint, locks []Lock, authz *PermissionStore, now time.Time) *Reconciliation {
	lockByStep := map[string]Lock{}
	for _, l := range locks {
		if l.Active {
			lockByStep[l.StepID] = l
		}
	}
	oldByID := map[string]Step{}
	for _, s := range oldPlan.Steps {
		oldByID[s.ID] = s
	}
	newByID := map[string]Step{}
	for _, s := range newPlan.Steps {
		newByID[s.ID] = s
	}
	if cp == nil {
		cp = &Checkpoint{Nodes: map[string]NodeRecord{}}
	}

	changes := DiffPlans(oldPlan, newPlan)
	rec := &Reconciliation{
		Snapshot: Snapshot{
			CreatedAt:       now,
			FromVersion:     oldPlan.Version,
			ToVersion:       newPlan.Version,
			GoalBefore:      oldPlan.Goal.Text,
			GoalAfter:       newPlan.Goal.Text,
			Changes:         changes,
			OldDependencies: DependencyEdges(oldPlan),
			NewDependencies: DependencyEdges(newPlan),
			PreservedReads:  []string{},
		},
	}

	permOK := func(scope string) bool {
		if authz == nil {
			return true
		}
		return authz.Allowed(scope)
	}
	hasLockConflict := false
	hasPermBlocker := false

	for _, ch := range changes {
		id := ch.StepID
		oldStep := oldByID[id]
		newStep := newByID[id]
		runtime := cp.Nodes[id]
		_, manuallyLocked := lockByStep[id]
		locked := manuallyLocked || oldStep.Locked || newStep.Locked

		d := Decision{
			StepID: id, FromVersion: oldPlan.Version, ToVersion: newPlan.Version,
			Locked: locked, DependsOld: ch.OldDependsOn, DependsNew: ch.NewDependsOn,
		}
		if newStep.ID != "" {
			d.Kind = newStep.Kind
			d.Scope = newStep.Scope
			d.PermissionOK = permOK(newStep.Scope)
		} else {
			d.Kind = oldStep.Kind
			d.Scope = oldStep.Scope
			d.PermissionOK = permOK(oldStep.Scope)
		}

		switch ch.Type {
		case ChangeUnchanged:
			switch runtime.State {
			case NodeDone, NodePreserved:
				if locked {
					d.Action = ActionLockKeep
					d.Reason = "人工锁定项且定义未变，锁定保留，已完成结果与新旧依赖均不动"
				} else if oldStep.Kind == StepRead {
					d.Action = ActionPreserve
					d.Reason = "已完成读取且步骤定义未变：保留读取结果，不重新执行"
					rec.Snapshot.PreservedReads = append(rec.Snapshot.PreservedReads, id)
				} else {
					d.Action = ActionKeep
					d.Reason = "已完成写入不在版本差异范围内：保留其副作用与结果"
				}
			case NodeRunning:
				d.Action = ActionKeep
				d.Reason = "步骤定义未变且在途：结果到达后按当前版本正常入账"
			default:
				if locked {
					d.Action = ActionLockKeep
					d.Reason = "人工锁定项且定义未变：按新计划继续，不自动撤销"
				} else {
					d.Action = ActionKeep
					d.Reason = "步骤定义未变：依赖满足后按当前计划继续"
				}
			}

		case ChangeAdded:
			d.Action = ActionExecute
			d.Reason = "新计划新增步骤，按新依赖顺序执行"
			if !d.PermissionOK {
				rec.Snapshot.Blockers = append(rec.Snapshot.Blockers, Blocker{
					Kind: "permission", StepID: id,
					Reason: fmt.Sprintf("新步骤 %s 所需权限 %s 当前未授予，执行前将阻塞", id, d.Scope),
				})
				hasPermBlocker = true
			}

		case ChangeRemoved:
			if locked {
				d.Action = ActionLockConflict
				d.Reason = "人工锁定的步骤被新计划移除：不得自动撤销，等待人工解锁或把步骤加回新计划"
				rec.Snapshot.Blockers = append(rec.Snapshot.Blockers, Blocker{
					Kind: "lock", StepID: id, Reason: d.Reason,
				})
				hasLockConflict = true
				break
			}
			if oldStep.Kind == StepRead {
				switch runtime.State {
				case NodeDone, NodePreserved, NodeRunning:
					d.Action = ActionRetireEvidence
					d.Reason = "读取无外部副作用：旧读取结果保留为证据，不触发任何写入"
					rec.Snapshot.RetiredReads = append(rec.Snapshot.RetiredReads, id)
				default:
					d.Action = ActionCancel
					d.Reason = "旧计划读取步骤已移除且未完成：取消，不派发"
				}
			} else {
				switch runtime.State {
				case NodeDone, NodeRunning:
					d.Action = ActionRevoke
					d.Reason = "旧计划写入步骤被移除：撤销受影响副作用，迟到结果只能作证据"
					ok := permOK(oldStep.Scope)
					d.PermissionOK = ok
					rb := RollbackPoint{
						RunID: oldPlan.RunID, StepID: id, PlanVersion: oldPlan.Version,
						Kind: StepWrite, Scope: oldStep.Scope, Targets: append([]string(nil), oldStep.Targets...),
						SideEffectID: runtime.SideEffectID, Action: "compensate",
						Status: "pending", Reason: d.Reason, CreatedAt: now,
					}
					rec.NewRollbacks = append(rec.NewRollbacks, rb)
					if !ok {
						hasPermBlocker = true
						rec.Snapshot.Blockers = append(rec.Snapshot.Blockers, Blocker{
							Kind: "permission", StepID: id,
							Reason: fmt.Sprintf("撤销 %s 的副作用需要权限 %s，当前未授予：回退点挂起，授权后可重试补偿", id, oldStep.Scope),
						})
					}
				case NodeRevoked:
					d.Action = ActionRevoke
					d.Reason = "该写入此前已撤销/补偿"
				default:
					d.Action = ActionCancel
					d.Reason = "旧计划写入步骤已移除且尚未开始：立即取消，网关不会收到派发"
				}
			}

		case ChangeChanged:
			if locked {
				d.Action = ActionLockConflict
				d.Reason = "人工锁定步骤的定义在新计划中发生变化：不自动撤销旧副作用，等待人工裁决"
				rec.Snapshot.Blockers = append(rec.Snapshot.Blockers, Blocker{
					Kind: "lock", StepID: id, Reason: d.Reason,
				})
				hasLockConflict = true
				break
			}
			if oldStep.Kind == StepRead {
				switch runtime.State {
				case NodeDone, NodePreserved, NodeRunning:
					d.Action = ActionReread
					d.Reason = "读取定义（目标/参数/依赖）已变更：旧结果留证，按新版本重新读取"
				default:
					d.Action = ActionReplan
					d.Reason = "读取步骤定义变更且未完成：按新定义执行"
				}
			} else {
				switch runtime.State {
				case NodeDone, NodeRunning:
					d.Action = ActionRevoke
					d.Reason = "写入步骤定义变更：先撤销旧版本副作用，再按新定义执行"
					ok := permOK(oldStep.Scope)
					d.PermissionOK = ok
					rb := RollbackPoint{
						RunID: oldPlan.RunID, StepID: id, PlanVersion: oldPlan.Version,
						Kind: StepWrite, Scope: oldStep.Scope, Targets: append([]string(nil), oldStep.Targets...),
						SideEffectID: runtime.SideEffectID, Action: "compensate",
						Status: "pending", Reason: d.Reason, CreatedAt: now,
					}
					rec.NewRollbacks = append(rec.NewRollbacks, rb)
					if !ok {
						hasPermBlocker = true
						rec.Snapshot.Blockers = append(rec.Snapshot.Blockers, Blocker{
							Kind: "permission", StepID: id,
							Reason: fmt.Sprintf("撤销变更写入 %s 需要权限 %s，当前未授予：回退点挂起", id, oldStep.Scope),
						})
					}
				case NodeRevoked:
					d.Action = ActionReplan
					d.Reason = "旧副作用已撤销：按新定义重新执行"
				default:
					d.Action = ActionReplan
					d.Reason = "写入步骤定义变更且未完成：按新定义执行"
				}
			}
		}
		rec.Snapshot.Decisions = append(rec.Snapshot.Decisions, d)
	}

	switch {
	case hasLockConflict:
		rec.Snapshot.Status = "awaiting_lock"
	case hasPermBlocker:
		rec.Snapshot.Status = "awaiting_permission"
	default:
		rec.Snapshot.Status = "reconciled"
	}
	return rec
}

// DecisionFor returns the decision for a step id.
func DecisionFor(snap *Snapshot, stepID string) (Decision, bool) {
	if snap == nil {
		return Decision{}, false
	}
	for _, d := range snap.Decisions {
		if d.StepID == stepID {
			return d, true
		}
	}
	return Decision{}, false
}
