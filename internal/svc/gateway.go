package svc

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	ErrRevoked      = errors.New("svc: permission revoked")
	ErrLeaseInvalid = errors.New("svc: lease invalid or expired")
)

// Approval is issued by the executor right before dispatching a node action.
type Approval struct {
	ID          string    `json:"id"`
	NodeID      string    `json:"nodeId"`
	LeaseID     string    `json:"leaseId"`
	Kind        NodeKind  `json:"kind"`
	Scope       Scope     `json:"scope"`
	PermVersion int64     `json:"permVersion"`
	IssuedAt    time.Time `json:"issuedAt"`
}

// Result is a tool response for a dispatched node.
type Result struct {
	NodeID     string `json:"nodeId"`
	LeaseID    string `json:"leaseId"`
	ApprovalID string `json:"approvalId"`
	Output     string `json:"output"`
}

// LeaseChecker validates whether a lease is still the live one.
type LeaseChecker interface {
	Valid(leaseID string) bool
}

// Gateway dispatches a node action to a tool backend.
type Gateway interface {
	Dispatch(ctx context.Context, a Approval, n Node) (Result, error)
}

// MockGateway returns canned responses for tests and local demos.
// It re-verifies the approval against the live permission store and the
// lease checker on every call, so a mocked success can never bypass a
// revocation that is already in effect.
type MockGateway struct {
	Perms      *PermissionStore
	Leases     LeaseChecker
	Responses  map[string]string
	OnDispatch func(n Node) // hook: may revoke permissions mid-flight

	mu    sync.Mutex
	Calls []string
}

func (m *MockGateway) Dispatch(ctx context.Context, a Approval, n Node) (Result, error) {
	m.mu.Lock()
	m.Calls = append(m.Calls, n.ID)
	m.mu.Unlock()

	if m.Leases != nil && !m.Leases.Valid(a.LeaseID) {
		return Result{}, ErrLeaseInvalid
	}
	if m.Perms != nil && !m.Perms.Allowed(a.Scope) {
		return Result{}, ErrRevoked
	}
	if m.OnDispatch != nil {
		m.OnDispatch(n) // revocation may happen here, while the call is in flight
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{
		NodeID:     n.ID,
		LeaseID:    a.LeaseID,
		ApprovalID: a.ID,
		Output:     m.Responses[n.ID],
	}, nil
}
