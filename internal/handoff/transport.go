package handoff

import (
	"context"
	"sync"
)

// Transport delivers a handoff package to the receiving executor's queue.
type Transport interface {
	Deliver(ctx context.Context, pkg *HandoffPackage) error
}

// DeliveryRecord captures one delivery attempt for assertions and tracing.
type DeliveryRecord struct {
	HandoffID string
	Attempt   int
	To        Executor
	Err       error
}

// MockTransport simulates the receiver's inbox. It can fail the next N
// deliveries, fail specific handoff IDs, and records every attempt.
type MockTransport struct {
	mu sync.Mutex

	failNext        int
	failIDs         map[string]int // handoffID -> remaining forced failures
	err             error
	records         []DeliveryRecord
	delivered       map[string]int // handoffID -> successful deliveries
	blockForHandoff map[string]chan struct{}
}

// NewMockTransport builds an empty mock inbox.
func NewMockTransport() *MockTransport {
	return &MockTransport{
		failIDs:         map[string]int{},
		delivered:       map[string]int{},
		blockForHandoff: map[string]chan struct{}{},
	}
}

// FailNext forces the next n Deliver calls to fail with err.
func (m *MockTransport) FailNext(n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext = n
	m.err = err
}

// FailID forces n failures for a specific handoff package ID.
func (m *MockTransport) FailID(id string, n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failIDs[id] = n
	m.err = err
}

// Deliver simulates inbox delivery with the configured failure injection.
func (m *MockTransport) Deliver(ctx context.Context, pkg *HandoffPackage) error {
	m.mu.Lock()
	rec := DeliveryRecord{HandoffID: pkg.ID, Attempt: pkg.Attempt, To: pkg.To}
	err := m.err
	if m.failNext > 0 {
		m.failNext--
	} else if remaining, ok := m.failIDs[pkg.ID]; ok && remaining > 0 {
		m.failIDs[pkg.ID] = remaining - 1
	} else {
		err = nil
	}
	gate := m.blockForHandoff[pkg.ID]
	if err != nil {
		rec.Err = err
		m.records = append(m.records, rec)
		m.mu.Unlock()
		return err
	}
	m.records = append(m.records, rec)
	m.delivered[pkg.ID]++
	m.mu.Unlock()

	// Optional gate lets tests hold a delivery open to assert concurrency.
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Records returns a copy of all delivery attempts.
func (m *MockTransport) Records() []DeliveryRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DeliveryRecord, len(m.records))
	copy(out, m.records)
	return out
}

// DeliveryCount reports successful deliveries for a package (dedup check).
func (m *MockTransport) DeliveryCount(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.delivered[id]
}
