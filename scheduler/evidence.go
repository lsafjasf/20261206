package scheduler

import (
	"sync"
	"time"

	"eventwake/domain"
	"eventwake/internal/jsonfile"
)

// 证据阶段常量。
const (
	PhaseEnqueued   = "enqueued"
	PhaseDuplicate  = "duplicate"
	PhaseRejected   = "rejected"
	PhaseDispatched = "dispatched"
)

// Evidence 是一次入队/去重/拒绝/唤醒动作的运行证据。
type Evidence struct {
	RequestID            string           `json:"request_id"`
	EventID              string           `json:"event_id"`
	TenantID             string           `json:"tenant_id"`
	AgentID              string           `json:"agent_id"`
	Source               string           `json:"source"`
	Version              int              `json:"version"`
	Priority             domain.Priority  `json:"priority"`
	Risk                 domain.RiskLevel `json:"risk"`
	Phase                string           `json:"phase"`
	Status               domain.Status    `json:"status"`
	Reason               string           `json:"reason,omitempty"`
	At                   time.Time        `json:"at"`
	QueuePosition        int              `json:"queue_position"`
	QueueDepth           int              `json:"queue_depth"`
	WaitMillis           int64            `json:"wait_millis"`
	Starved              bool             `json:"starved"`
	QuotaRemainingBefore int              `json:"quota_remaining_before,omitempty"`
	DecisionPosition     int              `json:"decision_position,omitempty"`
}

// EvidenceLog 把每条证据以 JSONL 落盘，保证运行可追溯。
type EvidenceLog struct {
	path string
	mu   sync.Mutex
}

// NewEvidenceLog 创建证据日志。
func NewEvidenceLog(path string) *EvidenceLog {
	return &EvidenceLog{path: path}
}

// Path 返回证据文件路径。
func (l *EvidenceLog) Path() string { return l.path }

// Append 追加一条证据。
func (l *EvidenceLog) Append(e Evidence) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return jsonfile.AppendJSONL(l.path, e)
}
