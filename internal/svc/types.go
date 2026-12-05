package svc

import "time"

// Scope names a permission scope required to perform a node action.
type Scope string

const (
	ScopeFSRead   Scope = "fs:read"
	ScopeFSWrite  Scope = "fs:write"
	ScopeNetFetch Scope = "net:fetch"
)

// NodeKind classifies the side-effect profile of a node.
type NodeKind string

const (
	NodeRead  NodeKind = "read"
	NodeWrite NodeKind = "write"
)

// Node is one unit of work in a task plan.
type Node struct {
	ID        string   `json:"id"`
	Kind      NodeKind `json:"kind"`
	Scope     Scope    `json:"scope"`
	Provides  string   `json:"provides,omitempty"`
	Targets   []string `json:"targets,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

type TaskState string

const (
	TaskPending   TaskState = "pending"
	TaskRunning   TaskState = "running"
	TaskBlocked   TaskState = "blocked"
	TaskCompleted TaskState = "completed"
)

type Task struct {
	ID        string    `json:"id"`
	Nodes     []Node    `json:"nodes"`
	State     TaskState `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
}

type NodeState string

const (
	NodePending   NodeState = "pending"
	NodeRunning   NodeState = "running"
	NodeDone      NodeState = "done"
	NodeBlocked   NodeState = "blocked"
	NodeCancelled NodeState = "cancelled"
)

type NodeRecord struct {
	State  NodeState `json:"state"`
	Result string    `json:"result,omitempty"`
	Reason string    `json:"reason,omitempty"`
}

// Event types recorded in the checkpoint log.
const (
	EvDispatched  = "dispatched"
	EvCompleted   = "completed"
	EvBlocked     = "blocked"
	EvCancelled   = "cancelled"
	EvInvalidated = "invalidated"
	EvResumed     = "resumed"
	EvLease       = "lease"
)

type Event struct {
	Seq    int       `json:"seq"`
	At     time.Time `json:"at"`
	NodeID string    `json:"nodeId,omitempty"`
	Type   string    `json:"type"`
	Detail string    `json:"detail,omitempty"`
}

type Lease struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	Operator  string    `json:"operator"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Revoked   bool      `json:"revoked"`
}

// Checkpoint is the durable execution state of a task.
type Checkpoint struct {
	TaskID      string                `json:"taskId"`
	PermVersion int64                 `json:"permVersion"`
	LeaseID     string                `json:"leaseId,omitempty"`
	Leases      []Lease               `json:"leases,omitempty"`
	Nodes       map[string]NodeRecord `json:"nodes"`
	Events      []Event               `json:"events,omitempty"`
	UpdatedAt   time.Time             `json:"updatedAt"`
}

// AuditEntry records who performed a sensitive operation.
type AuditEntry struct {
	At       time.Time `json:"at"`
	Operator string    `json:"operator"`
	Action   string    `json:"action"`
	TaskID   string    `json:"taskId,omitempty"`
	Scope    Scope     `json:"scope,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}
