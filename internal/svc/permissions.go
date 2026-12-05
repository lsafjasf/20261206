package svc

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// PermChange is one grant/revoke entry in the snapshot history.
type PermChange struct {
	At       time.Time `json:"at"`
	Operator string    `json:"operator"`
	Action   string    `json:"action"` // "grant" | "revoke"
	Scope    Scope     `json:"scope"`
}

// PermissionSnapshot is the versioned, persisted permission state.
type PermissionSnapshot struct {
	Version   int64          `json:"version"`
	Grants    map[Scope]bool `json:"grants"`
	History   []PermChange   `json:"history,omitempty"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

// PermissionStore keeps the live snapshot and persists every change.
// Allowed always reads the current snapshot, never a cached per-caller copy.
type PermissionStore struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
	snap PermissionSnapshot

	// OnChange, if set, is called after every persisted grant/revoke so
	// callers can append an audit record with the operator.
	OnChange func(c PermChange)
}

func LoadPermissions(path string) (*PermissionStore, error) {
	p := &PermissionStore{path: path, now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		p.snap = PermissionSnapshot{Version: 0, Grants: map[Scope]bool{}, UpdatedAt: p.now()}
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := jsonUnmarshal(data, &p.snap); err != nil {
		return nil, fmt.Errorf("load permissions: %w", err)
	}
	if p.snap.Grants == nil {
		p.snap.Grants = map[Scope]bool{}
	}
	return p, nil
}

// Allowed reports whether the scope is currently granted.
func (p *PermissionStore) Allowed(s Scope) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap.Grants[s]
}

func (p *PermissionStore) Version() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap.Version
}

func (p *PermissionStore) Snapshot() PermissionSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap
}

func (p *PermissionStore) Grant(s Scope, operator string) (PermissionSnapshot, error) {
	return p.change(s, operator, "grant", true)
}

func (p *PermissionStore) Revoke(s Scope, operator string) (PermissionSnapshot, error) {
	return p.change(s, operator, "revoke", false)
}

func (p *PermissionStore) change(s Scope, operator, action string, granted bool) (PermissionSnapshot, error) {
	if operator == "" {
		return PermissionSnapshot{}, errors.New("svc: operator is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap.Version++
	p.snap.Grants[s] = granted
	p.snap.UpdatedAt = p.now()
	p.snap.History = append(p.snap.History, PermChange{
		At: p.snap.UpdatedAt, Operator: operator, Action: action, Scope: s,
	})
	if err := writeJSONAtomic(p.path, p.snap); err != nil {
		return PermissionSnapshot{}, err
	}
	if p.OnChange != nil {
		p.OnChange(p.snap.History[len(p.snap.History)-1])
	}
	return p.snap, nil
}
