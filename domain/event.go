package domain

import (
	"fmt"
	"strconv"
	"time"
)

// Priority 越大优先级越高。
type Priority int

const (
	PriorityLow  Priority = 1
	PriorityHigh Priority = 10
)

func (p Priority) String() string {
	switch p {
	case PriorityLow:
		return "low"
	case PriorityHigh:
		return "high"
	default:
		return "p" + strconv.Itoa(int(p))
	}
}

func (p Priority) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

func (p *Priority) UnmarshalText(b []byte) error {
	switch string(b) {
	case "low":
		*p = PriorityLow
	case "high":
		*p = PriorityHigh
	default:
		if v, err := strconv.Atoi(string(b)); err == nil {
			*p = Priority(v)
		} else {
			return fmt.Errorf("unknown priority %q", b)
		}
	}
	return nil
}

// RiskLevel 越大风险越高。
type RiskLevel int

const (
	RiskLow    RiskLevel = 1
	RiskMedium RiskLevel = 5
	RiskHigh   RiskLevel = 10
)

func (r RiskLevel) String() string {
	switch r {
	case RiskLow:
		return "low"
	case RiskMedium:
		return "medium"
	case RiskHigh:
		return "high"
	default:
		return "r" + strconv.Itoa(int(r))
	}
}

func (r RiskLevel) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

func (r *RiskLevel) UnmarshalText(b []byte) error {
	switch string(b) {
	case "low":
		*r = RiskLow
	case "medium":
		*r = RiskMedium
	case "high":
		*r = RiskHigh
	default:
		if v, err := strconv.Atoi(string(b)); err == nil {
			*r = RiskLevel(v)
		} else {
			return fmt.Errorf("unknown risk %q", b)
		}
	}
	return nil
}

// Status 是事件/请求的处理状态。
type Status string

const (
	StatusQueued       Status = "queued"
	StatusWoken        Status = "woken"
	StatusDuplicate    Status = "duplicate"
	StatusStale        Status = "stale"
	StatusExpired      Status = "expired"
	StatusQuotaRevoked Status = "quota_revoked"
)

// Event 是突发事件流中的业务事件。
type Event struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	TenantID   string    `json:"tenant_id"`
	AgentID    string    `json:"agent_id"`
	Priority   Priority  `json:"priority"`
	Risk       RiskLevel `json:"risk"`
	Version    int       `json:"version"`
	OccurredAt time.Time `json:"occurred_at"`
}

// Notification 是来源（本地 mock）投递的通知，重复通知携带相同的事件 ID。
type Notification struct {
	ID         string    `json:"id"`
	Event      Event     `json:"event"`
	Source     string    `json:"source"`
	ReceivedAt time.Time `json:"received_at"`
}

// DedupKey 同一事件、同一租户、同一智能体的重复通知视为重复。
func (n Notification) DedupKey() string {
	return n.Event.TenantID + "|" + n.Event.AgentID + "|" + n.Event.ID
}

// WakeRequest 是排队等待唤醒的请求，保留来源、处理状态与版本。
type WakeRequest struct {
	ID         string    `json:"id"`
	EventID    string    `json:"event_id"`
	Source     string    `json:"source"`
	TenantID   string    `json:"tenant_id"`
	AgentID    string    `json:"agent_id"`
	Priority   Priority  `json:"priority"`
	Risk       RiskLevel `json:"risk"`
	Version    int       `json:"version"`
	Status     Status    `json:"status"`
	EnqueuedAt time.Time `json:"enqueued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// DedupKey 与 Notification 保持一致，用于重复通知识别与恢复后去重。
func (r WakeRequest) DedupKey() string {
	return r.TenantID + "|" + r.AgentID + "|" + r.EventID
}
