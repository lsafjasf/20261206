// Package lease tracks resource leases and verifies their status.
package lease

import (
	"errors"
	"sort"
	"sync"
	"time"

	"reviewd/internal/model"
)

// ErrLeaseNotFound is returned when a lease ID is unknown.
var ErrLeaseNotFound = errors.New("lease not found")

// Manager keeps leases in memory and reconciles their status.
type Manager struct {
	mu     sync.Mutex
	leases map[string]*model.Lease
	now    func() time.Time
}

// NewManager creates an empty lease manager.
func NewManager() *Manager {
	return &Manager{leases: map[string]*model.Lease{}, now: time.Now}
}

// SetClock overrides the time source, used by tests and the mock.
func (m *Manager) SetClock(now func() time.Time) { m.now = now }

// Acquire creates an active lease for a resource.
func (m *Manager) Acquire(id, resource, holder string, ttl time.Duration) model.Lease {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := &model.Lease{
		ID:        id,
		Resource:  resource,
		Holder:    holder,
		Status:    "active",
		ExpiresAt: m.now().Add(ttl),
	}
	m.leases[id] = l
	return *l
}

// Release marks a lease as released.
func (m *Manager) Release(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[id]
	if !ok {
		return ErrLeaseNotFound
	}
	l.Status = "released"
	return nil
}

// Reconcile expires leases whose deadline has passed and returns the
// current snapshot sorted by ID.
func (m *Manager) Reconcile() []model.Lease {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Lease, 0, len(m.leases))
	for _, l := range m.leases {
		if l.Status == "active" && m.now().After(l.ExpiresAt) {
			l.Status = "expired"
		}
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Check verifies that a holder's lease on a resource is active.
func (m *Manager) Check(resource, holder string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.leases {
		if l.Resource == resource && l.Holder == holder && l.Status == "active" && m.now().Before(l.ExpiresAt) {
			return true
		}
	}
	return false
}
