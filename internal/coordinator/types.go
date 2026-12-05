package coordinator

import (
	"fmt"
	"time"
)

// TaskStatus is the persisted processing state of a task.
type TaskStatus string

const (
	StatusPending     TaskStatus = "pending"
	StatusRunning     TaskStatus = "running"
	StatusWaiting     TaskStatus = "waiting"
	StatusCancelled   TaskStatus = "cancelled"
	StatusInterrupted TaskStatus = "interrupted"
	StatusCompleted   TaskStatus = "completed"
	StatusFailed      TaskStatus = "failed"
)

// Caller records who invoked the task, preserving provenance across restarts.
type Caller struct {
	Service  string `json:"service"`
	Instance string `json:"instance"`
	Request  string `json:"request_id"`
}

// Checkpoint is a safe resume point. Only safe checkpoints may be resumed.
type Checkpoint struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	Safe      bool      `json:"safe"`
	CreatedAt time.Time `json:"created_at"`
	Detail    string    `json:"detail"`
}

// Lease is a held or pending resource lease with a TTL.
type Lease struct {
	Name       string    `json:"name"`
	Holder     string    `json:"holder,omitempty"`
	AcquiredAt time.Time `json:"acquired_at,omitempty"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
}

// BlockReason explains why a task is waiting, including what it holds/wants.
type BlockReason struct {
	TaskID     string    `json:"task_id"`
	WaitsFor   string    `json:"waits_for"`
	Reason     string    `json:"reason"`
	HeldLeases []string  `json:"held_leases"`
	Since      time.Time `json:"since"`
	Deadline   time.Time `json:"deadline,omitempty"`
	TimedOut   bool      `json:"timed_out"`
}

// Resolution records how a blockage was removed, versioned with the snapshot.
type Resolution struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // cancel | timeout | complete | resume | expire
	TaskID     string    `json:"task_id"`
	Released   []string  `json:"released_leases"`
	WakeUps    []string  `json:"woken_waiters"`
	Detail     string    `json:"detail"`
	ResolvedAt time.Time `json:"resolved_at"`
	Version    int       `json:"version"`
}

// Task is the persisted task aggregate including caller and processing state.
type Task struct {
	ID               string       `json:"id"`
	Caller           Caller       `json:"caller"`
	Status           TaskStatus   `json:"status"`
	HeldLeases       []string     `json:"held_leases"`
	WaitingFor       string       `json:"waiting_for,omitempty"`
	Checkpoints      []Checkpoint `json:"checkpoints"`
	LastCheckpointID string       `json:"last_checkpoint_id,omitempty"`
	Detail           string       `json:"detail,omitempty"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

// Snapshot is one immutable, versioned JSON document on disk.
type Snapshot struct {
	Version     int                     `json:"version"`
	WrittenAt   time.Time               `json:"written_at"`
	Tasks       map[string]*Task        `json:"tasks"`
	Leases      map[string]*Lease       `json:"leases"`
	Blocks      map[string]*BlockReason `json:"blocks"`
	Resolutions []Resolution            `json:"resolutions"`
}

// DeadlockError carries the wait-graph report back to API/mock callers.
type DeadlockError struct {
	Nodes   []string
	Path    []string
	Message string
}

func (e *DeadlockError) Error() string {
	return fmt.Sprintf("deadlock detected among %v: %s", e.Nodes, e.Message)
}
