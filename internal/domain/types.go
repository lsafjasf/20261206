package domain

import "time"

// TaskStatus 是本地任务的生命周期状态。
type TaskStatus string

const (
	StatusPending      TaskStatus = "PENDING"       // 已提交，等待外部结果
	StatusCallbackDone TaskStatus = "CALLBACK_DONE" // 已收到回包，等待对账
	StatusReconciled   TaskStatus = "RECONCILED"    // 已对账，本地与外部一致
	StatusConflict     TaskStatus = "CONFLICT"      // 对账冲突，等待人工裁决
)

// ExternalStatus 是外部系统的真实结果状态。
type ExternalStatus string

const (
	ExtPending ExternalStatus = "EXT_PENDING"
	ExtSuccess ExternalStatus = "EXT_SUCCESS"
	ExtFailed  ExternalStatus = "EXT_FAILED"
)

// ReconcileResult 是一次对账动作的结论。
type ReconcileResult string

const (
	ReconNoOp            ReconcileResult = "NO_OP"
	ReconBackfilled      ReconcileResult = "BACKFILLED"   // 外部成功但本地失败，仅补写状态
	ReconAdvanced        ReconcileResult = "ADVANCED"     // 本地落后，按外部结果推进
	ReconConflict        ReconcileResult = "CONFLICT"     // 记入冲突，等待裁决
	ReconAlreadyDone     ReconcileResult = "ALREADY_DONE" // 此前已对账
	ReconBlockedResubmit ReconcileResult = "BLOCKED_RESUBMIT"
)

// ConflictType 描述本地状态与外部真实结果之间的分歧类型。
type ConflictType string

const (
	ConflictLocalAhead ConflictType = "LOCAL_AHEAD" // 本地已记成功，外部仍处理中或失败
	ConflictDiverged   ConflictType = "DIVERGED"    // 两边都有终态但结论不一致
)

// Decision 是人工裁决动作。
type Decision string

const (
	DecisionCompensate   Decision = "COMPENSATE"    // 执行补偿（撤销/退款等）
	DecisionTrustLocal   Decision = "TRUST_LOCAL"   // 以本地为准，忽略外部差异
	DecisionReplayRemote Decision = "REPLAY_REMOTE" // 重新向外部提交
)

// CompensationResult 记录补偿执行结果。
type CompensationResult string

const (
	CompDone   CompensationResult = "COMPENSATED"
	CompFailed CompensationResult = "COMPENSATION_FAILED"
)

// Snapshot 是任务在某个处理时刻的历史快照，运行编号与处理状态一并保留。
type Snapshot struct {
	Run        int        `json:"run"`
	Status     TaskStatus `json:"status"`
	Note       string     `json:"note"`
	RecordedAt time.Time  `json:"recorded_at"`
}

// Task 是本地任务记录。
type Task struct {
	TaskID         string     `json:"task_id"`
	RequestID      string     `json:"request_id"`
	IdempotencyKey string     `json:"idempotency_key"`
	Version        string     `json:"version"` // 处理该任务的服务接口版本
	Status         TaskStatus `json:"status"`
	CurrentRun     int        `json:"current_run"`
	Snapshots      []Snapshot `json:"snapshots"`
	Reconciled     bool       `json:"reconciled"`
	ConflictID     string     `json:"conflict_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// ExternalRecord 是外部系统中的真实记录，以请求标识与幂等键双重对账。
type ExternalRecord struct {
	RequestID      string         `json:"request_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	Status         ExternalStatus `json:"status"`
	Run            int            `json:"run"`
	CallbackCount  int            `json:"callback_count"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// CallbackEvent 是一次外部回包内容。
type CallbackEvent struct {
	RequestID      string         `json:"request_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	Run            int            `json:"run"`
	Status         ExternalStatus `json:"status"`
	DeliveredAt    time.Time      `json:"delivered_at"`
}

// ConflictRecord 按版本记录冲突与人工裁决。
type ConflictRecord struct {
	ConflictID     string         `json:"conflict_id"`
	TaskID         string         `json:"task_id"`
	Version        string         `json:"version"`
	RequestID      string         `json:"request_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	LocalStatus    TaskStatus     `json:"local_status"`
	ExternalStatus ExternalStatus `json:"external_status"`
	ConflictType   ConflictType   `json:"conflict_type"`
	Decision       Decision       `json:"decision,omitempty"`
	DecidedBy      string         `json:"decided_by,omitempty"`
	DecidedAt      *time.Time     `json:"decided_at,omitempty"`
	Note           string         `json:"note,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// CompensationRecord 按版本记录补偿动作。
type CompensationRecord struct {
	CompensationID string             `json:"compensation_id"`
	ConflictID     string             `json:"conflict_id"`
	TaskID         string             `json:"task_id"`
	Version        string             `json:"version"`
	Decision       Decision           `json:"decision"`
	Result         CompensationResult `json:"result"`
	Detail         string             `json:"detail"`
	CreatedAt      time.Time          `json:"created_at"`
}
