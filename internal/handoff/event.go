package handoff

import "time"

// Event is an append-only audit record giving a traceable handoff history.
type Event struct {
	Seq       int64          `json:"seq"`
	Time      time.Time      `json:"time"`
	TaskID    string         `json:"taskId"`
	HandoffID string         `json:"handoffId,omitempty"`
	Actor     Executor       `json:"actor"`
	Type      string         `json:"type"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// Event types covering the full handoff lifecycle.
const (
	EvTaskCreated        = "task.created"
	EvWriteRejected      = "write.rejected"
	EvHandoffInitiated   = "handoff.initiated"
	EvHandoffDelivered   = "handoff.delivered"
	EvHandoffFailed      = "handoff.failed"
	EvHandoffAccepted    = "handoff.accepted"
	EvHandoffRejected    = "handoff.rejected"
	EvHandoffRetried     = "handoff.retried"
	EvLeaseRenewed       = "lease.renewed"
	EvLeaseExpired       = "lease.expired"
	EvSideEffectStarted  = "side_effect.started"
	EvSideEffectBlocked  = "side_effect.blocked"
	EvSideEffectDone     = "side_effect.done"
	EvSideEffectReplayed = "side_effect.replayed"
)
