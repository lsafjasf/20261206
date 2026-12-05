package replan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// PermChange is a grant/revoke event for the audit log.
type PermChange struct {
	At       time.Time `json:"at"`
	Scope    string    `json:"scope"`
	Allowed  bool      `json:"allowed"`
	Operator string    `json:"operator"`
}

// PermissionStore is the live permission snapshot. Scope checks are always
// evaluated against the current map; no authorization is cached across steps
// or reconciliations.
type PermissionStore struct {
	mu      sync.RWMutex
	dir     string
	grants  map[string]bool
	version int64
	history []PermChange

	// OnChange is invoked after a grant/revoke so the service can audit it.
	OnChange func(PermChange)
}

// NewPermissionStore returns an in-memory store with no grants.
func NewPermissionStore() *PermissionStore {
	return &PermissionStore{grants: map[string]bool{}}
}

// OpenPermissionStore loads permissions.json from dir (missing file => empty).
func OpenPermissionStore(dir string) (*PermissionStore, error) {
	p := NewPermissionStore()
	p.dir = dir
	data, err := os.ReadFile(filepath.Join(dir, "permissions.json"))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Version int64           `json:"version"`
		Grants  map[string]bool `json:"grants"`
		History []PermChange    `json:"history"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("permissions.json: %w", err)
	}
	p.version = doc.Version
	if doc.Grants != nil {
		p.grants = doc.Grants
	}
	p.history = doc.History
	return p, nil
}

// Allowed reports whether scope is currently granted.
func (p *PermissionStore) Allowed(scope string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.grants[scope]
}

// Version is the monotonically increasing permission snapshot version.
func (p *PermissionStore) Version() int64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.version
}

// Snapshot returns a copy of the grants map.
func (p *PermissionStore) Snapshot() map[string]bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]bool, len(p.grants))
	for k, v := range p.grants {
		out[k] = v
	}
	return out
}

// Grant adds a scope and persists the snapshot.
func (p *PermissionStore) Grant(scope, operator string) (PermChange, error) {
	p.mu.Lock()
	p.grants[scope] = true
	p.version++
	ch := PermChange{At: time.Now(), Scope: scope, Allowed: true, Operator: operator}
	p.history = append(p.history, ch)
	err := p.persistLocked()
	cb := p.OnChange
	p.mu.Unlock()
	if err != nil {
		return ch, err
	}
	if cb != nil {
		cb(ch)
	}
	return ch, nil
}

// Revoke removes a scope and persists the snapshot.
func (p *PermissionStore) Revoke(scope, operator string) (PermChange, error) {
	p.mu.Lock()
	delete(p.grants, scope)
	p.version++
	ch := PermChange{At: time.Now(), Scope: scope, Allowed: false, Operator: operator}
	p.history = append(p.history, ch)
	err := p.persistLocked()
	cb := p.OnChange
	p.mu.Unlock()
	if err != nil {
		return ch, err
	}
	if cb != nil {
		cb(ch)
	}
	return ch, nil
}

// Seed grants scopes without auditing (used by the local mock).
func (p *PermissionStore) Seed(scopes ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range scopes {
		p.grants[s] = true
	}
	p.version++
	_ = p.persistLocked()
}

func (p *PermissionStore) persistLocked() error {
	if p.dir == "" {
		return nil
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	doc := struct {
		Version int64           `json:"version"`
		Grants  map[string]bool `json:"grants"`
		History []PermChange    `json:"history"`
	}{Version: p.version, Grants: p.grants, History: p.history}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(p.dir, "permissions.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(p.dir, "permissions.json"))
}
