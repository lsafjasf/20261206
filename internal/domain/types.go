package domain

import "time"

// Alert 是本地 mock 来源投递的原始重复告警。
type Alert struct {
	AlertID     string    `json:"alertId"`
	RootRequest string    `json:"rootRequest"`
	Stage       string    `json:"stage"`
	Idempotency string    `json:"idempotencyKey"`
	TaskID      string    `json:"taskId"`
	Resource    string    `json:"resource"`
	Message     string    `json:"message"`
	OccurredAt  time.Time `json:"occurredAt"`
}

// DedupKey 是事件合并键：根请求 + 失败阶段 + 幂等键。
type DedupKey struct {
	RootRequest string `json:"rootRequest"`
	Stage       string `json:"stage"`
	Idempotency string `json:"idempotencyKey"`
}

// TaskStatus 是受影响任务的独立生命周期状态。
type TaskStatus string

const (
	TaskOpen      TaskStatus = "open"
	TaskRecovered TaskStatus = "recovered"
	TaskClosed    TaskStatus = "closed"
)

// Evidence 是可追溯执行记录之间共享的证据片段。
type Evidence struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Detail      string    `json:"detail"`
	CollectedAt time.Time `json:"collectedAt"`
}

// ExecRecord 是可追溯的执行记录：共享证据，但恢复动作各自独立。
type ExecRecord struct {
	ID          string    `json:"id"`
	CaseID      string    `json:"caseId"`
	TaskID      string    `json:"taskId,omitempty"`
	Action      string    `json:"action"`
	Outcome     string    `json:"outcome"`
	EvidenceIDs []string  `json:"evidenceIds"`
	Detail      string    `json:"detail"`
	At          time.Time `json:"at"`
}

// TaskRecord 记录合并后仍需分别跟踪的受影响任务。
type TaskRecord struct {
	ID          string     `json:"id"`
	CaseID      string     `json:"caseId"`
	Resource    string     `json:"resource"`
	Status      TaskStatus `json:"status"`
	FirstSeen   time.Time  `json:"firstSeen"`
	RecoveredAt *time.Time `json:"recoveredAt,omitempty"`
	ClosedAt    *time.Time `json:"closedAt,omitempty"`
	AlertCount  int        `json:"alertCount"`
}

// NotificationRecord 是按批次持久化的通知。
type NotificationRecord struct {
	ID        string    `json:"id"`
	BatchID   string    `json:"batchId"`
	CaseID    string    `json:"caseId"`
	TaskID    string    `json:"taskId"`
	Channel   string    `json:"channel"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// OwnerRecord 是按批次持久化的负责人指派。
type OwnerRecord struct {
	ID         string    `json:"id"`
	BatchID    string    `json:"batchId"`
	CaseID     string    `json:"caseId"`
	Owner      string    `json:"owner"`
	AssignedBy string    `json:"assignedBy"`
	AssignedAt time.Time `json:"assignedAt"`
}

// ClosureRecord 是按批次持久化的关闭结果，只针对单个任务。
type ClosureRecord struct {
	ID       string    `json:"id"`
	BatchID  string    `json:"batchId"`
	CaseID   string    `json:"caseId"`
	TaskID   string    `json:"taskId"`
	Result   string    `json:"result"`
	Reason   string    `json:"reason"`
	ClosedBy string    `json:"closedBy"`
	ClosedAt time.Time `json:"closedAt"`
}

// ReviewCase 是合并事件后进入复核队列的案件。
type ReviewCase struct {
	ID         string                 `json:"id"`
	Key        DedupKey               `json:"key"`
	Tasks      map[string]*TaskRecord `json:"tasks"`
	Evidence   map[string]*Evidence   `json:"evidence"`
	History    []*ExecRecord          `json:"history"`
	Owner      string                 `json:"owner,omitempty"`
	CreatedAt  time.Time              `json:"createdAt"`
	UpdatedAt  time.Time              `json:"updatedAt"`
	AlertCount int                    `json:"alertCount"`
	Notified   bool                   `json:"notified"`
}

// CaseStatus 汇总案件在复核队列中的状态。
type CaseStatus string

const (
	CaseOpen       CaseStatus = "open"
	CaseInRecovery CaseStatus = "in_recovery"
	CaseClosed     CaseStatus = "closed"
)

// Status 根据任务状态推断案件状态：任一任务恢复不会关闭其他项。
func (c *ReviewCase) Status() CaseStatus {
	recoveredOrClosed := 0
	for _, task := range c.Tasks {
		if task.Status == TaskOpen {
			if c.Owner != "" || recoveredOrClosed > 0 {
				return CaseInRecovery
			}
			return CaseOpen
		}
		recoveredOrClosed++
	}
	if recoveredOrClosed == len(c.Tasks) {
		allClosed := true
		for _, task := range c.Tasks {
			if task.Status != TaskClosed {
				allClosed = false
			}
		}
		if allClosed {
			return CaseClosed
		}
		return CaseInRecovery
	}
	return CaseInRecovery
}
