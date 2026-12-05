package domain

import "time"

// Approval is a durable manual release of one capability change.
type Approval struct {
	ChangeID string    `json:"change_id"`
	Caller   string    `json:"caller"`
	Note     string    `json:"note,omitempty"`
	At       time.Time `json:"at"`
}

// OldResult preserves the output of a completed step before it becomes stale.
type OldResult struct {
	PlanID   string     `json:"plan_id"`
	StepID   string     `json:"step_id"`
	ChangeID string     `json:"change_id"`
	Status   StepStatus `json:"status"`
	Result   StepResult `json:"result"`
	SavedAt  time.Time  `json:"saved_at"`
}

// WriteGate is the externally visible consequence of unresolved changes.
type WriteGate struct {
	Paused               bool     `json:"paused"`
	UnconfirmedChangeIDs []string `json:"unconfirmed_change_ids,omitempty"`
	Reason               string   `json:"reason,omitempty"`
}

// Batch is the unit of JSON persistence for diffs, manual approvals, old
// results, and failures. One scan or approval produces one immutable file.
type Batch struct {
	ID         string      `json:"id"`
	Sequence   int         `json:"sequence"`
	Trigger    string      `json:"trigger"`
	Caller     string      `json:"caller"`
	CreatedAt  time.Time   `json:"created_at"`
	Changes    []Change    `json:"changes,omitempty"`
	Approvals  []Approval  `json:"approvals,omitempty"`
	OldResults []OldResult `json:"old_results,omitempty"`
	Failures   []Failure   `json:"failures,omitempty"`
	Gate       WriteGate   `json:"write_gate"`
}

// BatchSummary is used by the batch index endpoint.
type BatchSummary struct {
	ID             string    `json:"id"`
	Sequence       int       `json:"sequence"`
	Trigger        string    `json:"trigger"`
	Caller         string    `json:"caller"`
	CreatedAt      time.Time `json:"created_at"`
	ChangeCount    int       `json:"change_count"`
	ApprovalCount  int       `json:"approval_count"`
	OldResultCount int       `json:"old_result_count"`
	FailureCount   int       `json:"failure_count"`
	GatePaused     bool      `json:"gate_paused"`
}

// Summary returns a compact index record.
func (b Batch) Summary() BatchSummary {
	return BatchSummary{
		ID: b.ID, Sequence: b.Sequence, Trigger: b.Trigger, Caller: b.Caller,
		CreatedAt: b.CreatedAt, ChangeCount: len(b.Changes),
		ApprovalCount: len(b.Approvals), OldResultCount: len(b.OldResults),
		FailureCount: len(b.Failures), GatePaused: b.Gate.Paused,
	}
}

// State is the mutable engine state persisted outside immutable batches.
type State struct {
	Baseline      Snapshot  `json:"baseline"`
	Changes       []Change  `json:"changes"`
	Plans         []Plan    `json:"plans"`
	NextChangeSeq int       `json:"next_change_seq"`
	UpdatedAt     time.Time `json:"updated_at"`
}
