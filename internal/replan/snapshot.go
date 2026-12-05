package replan

import (
	"sort"
	"time"
)

// DecisionAction is the reconciliation disposition for one step.
type DecisionAction string

const (
	ActionExecute        DecisionAction = "execute"         // 新增/可运行：按新计划执行
	ActionKeep           DecisionAction = "keep"            // 未受影响：维持现状继续
	ActionPreserve       DecisionAction = "preserve"        // 已完成读取且定义未变：保留结果
	ActionReread         DecisionAction = "reread"          // 已完成读取定义变更：旧结果留证后重读
	ActionReplan         DecisionAction = "replan"          // 未完成步骤定义/依赖变更：按新定义执行
	ActionRevoke         DecisionAction = "revoke"          // 受影响写入：撤销/补偿
	ActionCancel         DecisionAction = "cancel"          // 未开始步骤随旧计划移除：取消
	ActionRetireEvidence DecisionAction = "retire_evidence" // 旧读取移出计划：结果仅作证据
	ActionLockKeep       DecisionAction = "lock_keep"       // 人工锁定且未冲突：锁定保留
	ActionLockConflict   DecisionAction = "lock_conflict"   // 锁定项会被 diff 改动/删除：需人工裁决
)

// Decision is the per-step reconciliation verdict.
type Decision struct {
	StepID       string         `json:"step_id"`
	Action       DecisionAction `json:"action"`
	Kind         StepKind       `json:"kind"`
	Reason       string         `json:"reason"`
	FromVersion  string         `json:"from_version"`
	ToVersion    string         `json:"to_version"`
	Locked       bool           `json:"locked"`
	Scope        string         `json:"scope,omitempty"`
	PermissionOK bool           `json:"permission_ok"`
	RollbackID   string         `json:"rollback_id,omitempty"`
	DependsOld   []string       `json:"depends_old,omitempty"`
	DependsNew   []string       `json:"depends_new,omitempty"`
}

// Blocker describes a condition that prevents automatic continuation.
type Blocker struct {
	Kind       string `json:"kind"` // permission | lock
	StepID     string `json:"step_id"`
	Reason     string `json:"reason"`
	RollbackID string `json:"rollback_id,omitempty"`
}

// DedupReport records how many duplicate entries were collapsed.
type DedupReport struct {
	ChangesBefore    int `json:"changes_before"`
	ChangesAfter     int `json:"changes_after"`
	ChangesDropped   int `json:"changes_dropped"`
	RollbacksBefore  int `json:"rollbacks_before"`
	RollbacksAfter   int `json:"rollbacks_after"`
	RollbacksDropped int `json:"rollbacks_dropped"`
	LocksBefore      int `json:"locks_before"`
	LocksAfter       int `json:"locks_after"`
	LocksDropped     int `json:"locks_dropped"`
}

// Snapshot is the deduplicated JSON file snapshot of one reconciliation.
type Snapshot struct {
	ID              string          `json:"id"`
	RunID           string          `json:"run_id"`
	CreatedAt       time.Time       `json:"created_at"`
	FromVersion     string          `json:"from_version"`
	ToVersion       string          `json:"to_version"`
	GoalBefore      string          `json:"goal_before"`
	GoalAfter       string          `json:"goal_after"`
	Status          string          `json:"status"` // reconciled | awaiting_permission | awaiting_lock
	Changes         []Change        `json:"changes"`
	OldDependencies []Edge          `json:"old_dependencies"`
	NewDependencies []Edge          `json:"new_dependencies"`
	Decisions       []Decision      `json:"decisions"`
	RollbackPoints  []RollbackPoint `json:"rollback_points"`
	Locks           []Lock          `json:"locks"`
	PreservedReads  []string        `json:"preserved_reads"`
	RetiredReads    []string        `json:"retired_reads,omitempty"`
	Blockers        []Blocker       `json:"blockers,omitempty"`
	Dedup           DedupReport     `json:"dedup"`
}

// DedupChanges collapses changes sharing the same stable key, keeping the
// first occurrence.
func DedupChanges(in []Change) []Change {
	seen := map[string]bool{}
	out := make([]Change, 0, len(in))
	for _, c := range in {
		k := c.DedupKey()
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// DedupRollbacks collapses rollback points by id (and by step+version when id
// is missing).
func DedupRollbacks(in []RollbackPoint) []RollbackPoint {
	seenID := map[string]bool{}
	seenNatural := map[string]bool{}
	out := make([]RollbackPoint, 0, len(in))
	for _, r := range in {
		if r.ID != "" {
			if seenID[r.ID] {
				continue
			}
			seenID[r.ID] = true
		}
		nat := r.RunID + "|" + r.StepID + "|" + r.PlanVersion + "|" + r.Action
		if seenNatural[nat] {
			continue
		}
		seenNatural[nat] = true
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// DedupLocks collapses manual locks to one active lock per step id, keeping
// the newest record.
func DedupLocks(in []Lock) []Lock {
	byStep := map[string]Lock{}
	var order []string
	for _, l := range in {
		if !l.Active {
			continue
		}
		prev, ok := byStep[l.StepID]
		if !ok {
			byStep[l.StepID] = l
			order = append(order, l.StepID)
			continue
		}
		if l.CreatedAt.After(prev.CreatedAt) {
			byStep[l.StepID] = l
		}
	}
	out := make([]Lock, 0, len(order))
	for _, id := range order {
		out = append(out, byStep[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StepID < out[j].StepID })
	return out
}

// DedupSnapshot applies all deduplication rules and fills the report.
func DedupSnapshot(snap Snapshot) Snapshot {
	rep := DedupReport{
		ChangesBefore:   len(snap.Changes),
		RollbacksBefore: len(snap.RollbackPoints),
		LocksBefore:     len(snap.Locks),
	}
	snap.Changes = DedupChanges(snap.Changes)
	snap.RollbackPoints = DedupRollbacks(snap.RollbackPoints)
	snap.Locks = DedupLocks(snap.Locks)
	rep.ChangesAfter = len(snap.Changes)
	rep.ChangesDropped = rep.ChangesBefore - rep.ChangesAfter
	rep.RollbacksAfter = len(snap.RollbackPoints)
	rep.RollbacksDropped = rep.RollbacksBefore - rep.RollbacksAfter
	rep.LocksAfter = len(snap.Locks)
	rep.LocksDropped = rep.LocksBefore - rep.LocksAfter
	snap.Dedup = rep
	return snap
}
