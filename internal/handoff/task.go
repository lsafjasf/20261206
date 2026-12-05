package handoff

import "time"

// Task lifecycle states.
const (
	StateActive      = "active"
	StateHandingOff  = "handing_off"
	StateHandoffDone = "handoff_done"
	StateClosed      = "closed"
)

// Task is the aggregate root holding all mutable and frozen work state.
type Task struct {
	ID            string           `json:"id"`
	Title         string           `json:"title"`
	State         string           `json:"state"`
	Owner         Executor         `json:"owner"`
	ActiveLease   *Lease           `json:"activeLease,omitempty"`
	Drafts        []Draft          `json:"drafts"`
	Attachments   []Attachment     `json:"attachments"`
	Approvals     []ApprovalAction `json:"approvals"`
	Goals         []Goal           `json:"goals"`
	MemoryRefs    []MemoryRef      `json:"memoryRefs"`
	Checkpoints   []Checkpoint     `json:"checkpoints"`
	SideEffects   []SideEffectRun  `json:"sideEffects"`
	HandoffIDs    []string         `json:"handoffIds"`
	ActiveHandoff string           `json:"activeHandoff,omitempty"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}

// SideEffectRun records one idempotent side-effect execution.
type SideEffectRun struct {
	Key       string    `json:"key"`
	Executor  Executor  `json:"executor"`
	Result    string    `json:"result"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
}

// UnfinishedItems lists work still open at handoff time.
func (t *Task) UnfinishedItems() []string {
	items := make([]string, 0)
	for _, g := range t.Goals {
		if !g.Done {
			items = append(items, "goal:"+g.ID)
		}
	}
	for _, a := range t.Approvals {
		if a.Status == "pending" {
			items = append(items, "approval:"+a.ID)
		}
	}
	for _, c := range t.Checkpoints {
		items = append(items, "checkpoint:"+c.ID)
	}
	return items
}

// HasDraft/Attachment/Approval helpers used by migration validation.
func (t *Task) draftIndex(id string) int {
	for i := range t.Drafts {
		if t.Drafts[i].ID == id {
			return i
		}
	}
	return -1
}

func (t *Task) sideEffectIndex(key string) int {
	for i := range t.SideEffects {
		if t.SideEffects[i].Key == key {
			return i
		}
	}
	return -1
}
