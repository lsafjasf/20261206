// Package taskstore 以 JSON 文件持久化长任务的协调状态与全部操作回执。
package taskstore

import "time"

// 任务生命周期状态。
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusTakenOver = "taken_over"
	StatusCompleted = "completed"
)

// 子任务处理状态。
const (
	SubPending   = "pending"
	SubRunning   = "running"
	SubSucceeded = "succeeded"
	SubFailed    = "failed"
)

// 回执动作。
const (
	ReceiptAcquire   = "acquire"
	ReceiptHeartbeat = "heartbeat"
	ReceiptProgress  = "progress"
	ReceiptSubtask   = "subtask_result"
	ReceiptRejection = "rejection"
	ReceiptTakeover  = "takeover"
	ReceiptRecover   = "recover"
	ReceiptComplete  = "complete"
)

// Subtask 描述一段可被断点恢复复用的读取/处理单元。
type Subtask struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	Owner     string     `json:"owner,omitempty"`
	Attempts  int        `json:"attempts"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	LastError string     `json:"lastError,omitempty"`
	// Checkpoint 记录已完成的读取位点，恢复时从该位点继续而非重头读取。
	Checkpoint string `json:"checkpoint,omitempty"`
	Result     any    `json:"result,omitempty"`
}

// StallEvidence 是可核对的停滞证据，解释为什么心跳仍然新鲜却判定停滞。
type StallEvidence struct {
	Kind        string         `json:"kind"`
	Description string         `json:"description"`
	SubtaskID   string         `json:"subtaskId,omitempty"`
	ObservedAt  time.Time      `json:"observedAt"`
	Detail      map[string]any `json:"detail,omitempty"`
}

// TakeoverRecord 记录一次接管判定的完整依据。
type TakeoverRecord struct {
	FromOwner       string          `json:"fromOwner,omitempty"`
	ToOwner         string          `json:"toOwner"`
	FromFencing     int64           `json:"fromFencing,omitempty"`
	NewFencing      int64           `json:"newFencing"`
	At              time.Time       `json:"at"`
	Reasons         []string        `json:"reasons"`
	Evidence        []StallEvidence `json:"evidence"`
	LeaseExpired    bool            `json:"leaseExpired"`
	LeaseExpiresAt  *time.Time      `json:"leaseExpiresAt,omitempty"`
	ProgressStalled bool            `json:"progressStalled"`
}

// Receipt 是每次写操作（含被拒绝的操作）的持久化回执。
type Receipt struct {
	ID           int64          `json:"id"`
	Action       string         `json:"action"`
	At           time.Time      `json:"at"`
	Worker       string         `json:"worker,omitempty"`
	FencingToken int64          `json:"fencingToken,omitempty"`
	RequestID    string         `json:"requestId,omitempty"`
	Accepted     bool           `json:"accepted"`
	Duplicate    bool           `json:"duplicate,omitempty"`
	Reason       string         `json:"reason,omitempty"`
	Detail       map[string]any `json:"detail,omitempty"`
}

// State 是单个长任务的完整可持久化状态。
type State struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"`

	Owner          string     `json:"owner,omitempty"`
	FencingToken   int64      `json:"fencingToken"`
	LeaseExpiresAt *time.Time `json:"leaseExpiresAt,omitempty"`

	// LastHeartbeatAt 仅表示 worker 还活着，不代表有实际进展。
	LastHeartbeatAt *time.Time `json:"lastHeartbeatAt,omitempty"`
	// LastProgressAt 才是最近一次真实进展时间，停滞判定以它为准。
	LastProgressAt *time.Time `json:"lastProgressAt,omitempty"`

	// GlobalOffset 是跨子任务累积的已完成读取偏移（单调递增），
	// 新执行者恢复未完成子任务时从该偏移继续，而不是从头读取。
	GlobalOffset int64 `json:"globalOffset,omitempty"`

	Subtasks      []Subtask        `json:"subtasks"`
	TakeoverLog   []TakeoverRecord `json:"takeoverLog,omitempty"`
	StallReasons  []StallEvidence  `json:"stallReasons,omitempty"`
	Receipts      []Receipt        `json:"receipts"`
	NextReceiptID int64            `json:"nextReceiptId"`

	// 幂等去重：requestID -> 回执 ID。
	SeenRequests map[string]int64 `json:"seenRequests,omitempty"`

	UpdatedAt time.Time `json:"updatedAt"`
}
