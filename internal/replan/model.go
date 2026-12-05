// Package replan implements plan-version reconciliation for a long-running
// agent: when the user changes the goal mid-run, the service compares plan
// versions, revokes only the affected steps, keeps completed reads, handles
// old/new dependencies under live permissions, and writes a deduplicated JSON
// snapshot of changes, rollback points and manual locks.
package replan

import "time"

// StepKind classifies a step by its side-effect profile.
type StepKind string

const (
	StepRead  StepKind = "read"  // 只读：无外部副作用，完成结果可跨版本保留
	StepWrite StepKind = "write" // 写入/副作用：受影响时需要撤销或补偿
)

// PermissionLevel is the coarse permission tier declared by a step.
// Live enforcement is performed against Scope in the permission store.
type PermissionLevel string

const (
	LevelReadonly PermissionLevel = "readonly"
	LevelStandard PermissionLevel = "standard"
	LevelAdmin    PermissionLevel = "admin"
)

// Step is one stable unit of a plan. Step IDs are stable across plan versions
// so the version diff can match the same logical step.
type Step struct {
	ID         string            `json:"id"`
	Title      string            `json:"title,omitempty"`
	Kind       StepKind          `json:"kind"`
	Tool       string            `json:"tool,omitempty"`
	Scope      string            `json:"scope"` // 如 fs:read / fs:write / db:read / db:write / net:fetch
	Level      PermissionLevel   `json:"level,omitempty"`
	Targets    []string          `json:"targets,omitempty"`
	Provides   []string          `json:"provides,omitempty"`
	DependsOn  []string          `json:"depends_on,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Locked     bool              `json:"locked,omitempty"`      // 计划中自带的人工锁定标记
	LockReason string            `json:"lock_reason,omitempty"` // 锁定原因
}

// Goal is the user objective. A goal revision accompanies every plan revision.
type Goal struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Revision  int       `json:"revision"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Plan is one immutable version of a run's plan.
type Plan struct {
	ID        string    `json:"id"`
	RunID     string    `json:"run_id"`
	Version   string    `json:"version"`
	Revision  int       `json:"revision"`
	Goal      Goal      `json:"goal"`
	Steps     []Step    `json:"steps"`
	CreatedBy string    `json:"created_by,omitempty"`
	Source    string    `json:"source,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// RunState is the lifecycle state of a plan run.
type RunState string

const (
	RunCreated     RunState = "created"
	RunRunning     RunState = "running"
	RunReconciling RunState = "reconciling"
	RunCompleted   RunState = "completed"
	RunBlocked     RunState = "blocked"
)

// Run aggregates the current plan pointer for an agent run.
type Run struct {
	ID             string    `json:"id"`
	GoalID         string    `json:"goal_id"`
	CurrentVersion string    `json:"current_version"`
	CurrentPlanID  string    `json:"current_plan_id"`
	State          RunState  `json:"state"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// NodeState is the runtime state of one stable step id.
type NodeState string

const (
	NodePending   NodeState = "pending"
	NodeRunning   NodeState = "running"
	NodeDone      NodeState = "done"      // 在当前（或被认可的）版本下完成
	NodePreserved NodeState = "preserved" // 版本变更后保留的已完成读取
	NodeRevoked   NodeState = "revoked"   // 受影响写入已撤销/补偿
	NodeCancelled NodeState = "cancelled" // 未开始步骤随旧计划移除而取消
	NodeBlocked   NodeState = "blocked"   // 权限或依赖未满足
	NodeRetired   NodeState = "retired"   // 旧读取随步骤移出计划，结果留证
)

// NodeRecord is the durable runtime record for a step.
type NodeRecord struct {
	StepID       string     `json:"step_id"`
	State        NodeState  `json:"state"`
	ExecVersion  string     `json:"exec_version,omitempty"`
	Output       string     `json:"output,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	Attempts     int        `json:"attempts"`
	SideEffectID string     `json:"side_effect_id,omitempty"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

// Event is one append-only execution/reconciliation event.
type Event struct {
	Seq     int       `json:"seq"`
	At      time.Time `json:"at"`
	StepID  string    `json:"step_id,omitempty"`
	Type    string    `json:"type"`
	Version string    `json:"version,omitempty"`
	Detail  string    `json:"detail,omitempty"`
}

// Checkpoint is the per-run durable execution state.
type Checkpoint struct {
	RunID     string                `json:"run_id"`
	Nodes     map[string]NodeRecord `json:"nodes"`
	Events    []Event               `json:"events,omitempty"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// Lock is a manual lock on a step. Locked steps are never auto-revoked by a
// plan diff; duplicates for the same step collapse to one active lock.
type Lock struct {
	ID        string     `json:"id"`
	RunID     string     `json:"run_id"`
	StepID    string     `json:"step_id"`
	Reason    string     `json:"reason"`
	LockedBy  string     `json:"locked_by"`
	Active    bool       `json:"active"`
	CreatedAt time.Time  `json:"created_at"`
	RemovedAt *time.Time `json:"removed_at,omitempty"`
}

// RollbackPoint records how an affected side effect is undone.
type RollbackPoint struct {
	ID            string     `json:"id"`
	RunID         string     `json:"run_id"`
	SnapshotID    string     `json:"snapshot_id,omitempty"`
	StepID        string     `json:"step_id"`
	PlanVersion   string     `json:"plan_version"`
	Kind          StepKind   `json:"kind"`
	Scope         string     `json:"scope"`
	Targets       []string   `json:"targets,omitempty"`
	SideEffectID  string     `json:"side_effect_id,omitempty"`
	Action        string     `json:"action"` // compensate | invalidate_evidence
	Status        string     `json:"status"` // pending | compensated | blocked_permission | evidence_only
	Reason        string     `json:"reason,omitempty"`
	Operator      string     `json:"operator,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	CompensatedAt *time.Time `json:"compensated_at,omitempty"`
}

// SideEffect is the ledger entry for a mock tool side effect.
type SideEffect struct {
	ID          string    `json:"id"`
	RunID       string    `json:"run_id"`
	StepID      string    `json:"step_id"`
	PlanVersion string    `json:"plan_version"`
	Tool        string    `json:"tool"`
	Kind        StepKind  `json:"kind"`
	Scope       string    `json:"scope"`
	Target      string    `json:"target"`
	Targets     []string  `json:"targets,omitempty"`
	Action      string    `json:"action"` // apply | compensate
	Status      string    `json:"status"` // in_flight | applied | compensated | failed
	Detail      string    `json:"detail,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Evidence stores results that must never drive writes: late old-version
// results, superseded read outputs and reconciliation captures.
type Evidence struct {
	ID          string    `json:"id"`
	RunID       string    `json:"run_id"`
	Kind        string    `json:"kind"`
	StepID      string    `json:"step_id,omitempty"`
	PlanVersion string    `json:"plan_version,omitempty"`
	Disposition string    `json:"disposition"` // evidence_only | accepted
	Reason      string    `json:"reason,omitempty"`
	Payload     any       `json:"payload,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// AuditEntry records sensitive operator actions.
type AuditEntry struct {
	At       time.Time `json:"at"`
	Operator string    `json:"operator"`
	Action   string    `json:"action"`
	RunID    string    `json:"run_id,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}
