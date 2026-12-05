package handoff

import "time"

// Executor identifies the agent/session currently allowed to mutate a task.
type Executor struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
}

// Draft is mutable work product owned by an executor.
type Draft struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Content  string            `json:"content"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Updated  time.Time         `json:"updated"`
}

// Attachment is a binary or document reference migrated with the handoff.
type Attachment struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	URI      string            `json:"uri"`
	SHA256   string            `json:"sha256,omitempty"`
	Size     int64             `json:"size,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// ApprovalAction is an action awaiting a human approval decision.
type ApprovalAction struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Payload   map[string]string `json:"payload,omitempty"`
	Requested time.Time         `json:"requested"`
	Status    string            `json:"status"` // pending | approved | rejected
}

// Goal carries the objective. Values are frozen into the snapshot at handoff.
type Goal struct {
	ID          string    `json:"id"`
	Description string    `json:"description"`
	Done        bool      `json:"done"`
	Updated     time.Time `json:"updated"`
}

// MemoryRef points at an external memory entry referenced by the task.
type MemoryRef struct {
	ID         string    `json:"id"`
	Store      string    `json:"store"`
	Key        string    `json:"key"`
	Digest     string    `json:"digest,omitempty"`
	Referenced time.Time `json:"referenced"`
}

// Checkpoint is a resumable progress marker.
type Checkpoint struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Offset  int64     `json:"offset"`
	Note    string    `json:"note,omitempty"`
	Updated time.Time `json:"updated"`
}

// Lease grants the receiver exclusive write access for a bounded window.
type Lease struct {
	Token     string    `json:"token"`
	Receiver  Executor  `json:"receiver"`
	GrantedAt time.Time `json:"grantedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	RenewedAt time.Time `json:"renewedAt,omitempty"`
}

// Valid reports whether the lease is held by holder and not expired at now.
func (l Lease) Valid(holder Executor, now time.Time) bool {
	return l.Token != "" &&
		l.Receiver.ID == holder.ID &&
		l.Receiver.Session == holder.Session &&
		!now.After(l.ExpiresAt)
}

// ContextSnapshot freezes goal/memory/checkpoint values at handoff time.
// Old values are preserved verbatim; later mutations never rewrite snapshots.
type ContextSnapshot struct {
	TakenAt     time.Time    `json:"takenAt"`
	Goals       []Goal       `json:"goals"`
	MemoryRefs  []MemoryRef  `json:"memoryRefs"`
	Checkpoints []Checkpoint `json:"checkpoints"`
}

// HandoffPackage is the full transfer unit produced on handoff.
type HandoffPackage struct {
	ID           string           `json:"id"`
	TaskID       string           `json:"taskId"`
	From         Executor         `json:"from"`
	To           Executor         `json:"to"`
	Reason       string           `json:"reason,omitempty"`
	Status       string           `json:"status"` // pending | delivered | accepted | rejected | failed
	Drafts       []Draft          `json:"drafts"`
	Attachments  []Attachment     `json:"attachments"`
	Approvals    []ApprovalAction `json:"approvals"`
	Snapshot     ContextSnapshot  `json:"snapshot"`
	Lease        Lease            `json:"lease"`
	Unfinished   []string         `json:"unfinished"`
	Attempt      int              `json:"attempt"`
	DeliveredAt  *time.Time       `json:"deliveredAt,omitempty"`
	AcceptedAt   *time.Time       `json:"acceptedAt,omitempty"`
	RejectReason string           `json:"rejectReason,omitempty"`
	LastError    string           `json:"lastError,omitempty"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
}
