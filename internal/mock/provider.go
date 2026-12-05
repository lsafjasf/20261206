// Package mock implements the local capability provider used by the service.
// It deliberately has no network dependency while retaining every caller,
// processing status, and failure for later inspection.
package mock

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/jsonfile"
)

const mockStateFile = "mock_state.json"

var (
	// ErrCapabilityExists rejects duplicate add operations.
	ErrCapabilityExists = errors.New("capability already exists")
	// ErrCapabilityNotFound rejects operations for unknown resources.
	ErrCapabilityNotFound = errors.New("capability not found")
	// ErrCapabilityDelayed marks a pending call to a future resource.
	ErrCapabilityDelayed = errors.New("capability delayed")
	// ErrCallerRequired rejects anonymous mock operations.
	ErrCallerRequired = errors.New("caller is required")
)

// CallStatus is the processing state of a mock operation.
type CallStatus string

const (
	CallSucceeded CallStatus = "succeeded"
	CallPending   CallStatus = "pending"
	CallFailed    CallStatus = "failed"
)

// CallRecord preserves who invoked the mock, what happened, and any failure.
type CallRecord struct {
	ID           string     `json:"id"`
	Caller       string     `json:"caller"`
	Operation    string     `json:"operation"`
	CapabilityID string     `json:"capability_id,omitempty"`
	Status       CallStatus `json:"status"`
	Error        string     `json:"error,omitempty"`
	At           time.Time  `json:"at"`
}

type diskState struct {
	Capabilities []domain.Capability `json:"capabilities"`
	Calls        []CallRecord        `json:"calls"`
	NextCallSeq  int                 `json:"next_call_seq"`
}

// Provider is a concurrency-safe in-process capability source.
type Provider struct {
	mu       sync.Mutex
	path     string
	caps     map[string]domain.Capability
	calls    []CallRecord
	nextCall int
	now      func() time.Time
}

// New opens or seeds a local mock provider rooted at dataDir.
func New(dataDir string) (*Provider, error) {
	p := &Provider{
		path:     dataDir + "/" + mockStateFile,
		caps:     map[string]domain.Capability{},
		nextCall: 1,
		now:      time.Now,
	}
	var state diskState
	found, err := jsonfile.Read(p.path, &state)
	if err != nil {
		return nil, err
	}
	if !found {
		for _, cap := range SeedCapabilities() {
			p.caps[cap.ID] = cap
		}
		return p, p.saveLocked()
	}
	for _, cap := range state.Capabilities {
		if err := cap.Validate(); err != nil {
			return nil, err
		}
		p.caps[cap.ID] = cap
	}
	p.calls = state.Calls
	if state.NextCallSeq > 0 {
		p.nextCall = state.NextCallSeq
	}
	return p, nil
}

// SeedCapabilities returns deterministic resources for an empty data directory.
func SeedCapabilities() []domain.Capability {
	return []domain.Capability{
		{ID: "model/assistant", Kind: domain.KindModel, Version: "gpt-4.1-mini",
			Attributes: map[string]string{"provider": "local"}},
		{ID: "tool/search", Kind: domain.KindTool, Version: "search-1"},
		{ID: "material/handbook", Kind: domain.KindMaterial, Version: "2026.10"},
	}
}

// List returns a deterministic copy of the current capability set.
func (p *Provider) List() []domain.Capability {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := make([]string, 0, len(p.caps))
	for id := range p.caps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]domain.Capability, 0, len(ids))
	for _, id := range ids {
		out = append(out, p.caps[id].Clone())
	}
	return out
}

// Get returns one capability copy.
func (p *Provider) Get(id string) (domain.Capability, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cap, ok := p.caps[id]
	return cap.Clone(), ok
}

// Add inserts a new capability. A duplicate is a recorded failure.
func (p *Provider) Add(caller string, cap domain.Capability) (domain.Capability, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Capability{}, ErrCallerRequired
	}
	if err := cap.Validate(); err != nil {
		p.recordFailure(caller, "capability.add", cap.ID, err)
		return domain.Capability{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.caps[cap.ID]; exists {
		err := fmt.Errorf("%w: capability %q", ErrCapabilityExists, cap.ID)
		p.recordFailureLocked(caller, "capability.add", cap.ID, err)
		_ = p.saveLocked()
		return domain.Capability{}, err
	}
	p.caps[cap.ID] = cap.Clone()
	p.recordLocked(caller, "capability.add", cap.ID, CallSucceeded, "")
	if err := p.saveLocked(); err != nil {
		return domain.Capability{}, err
	}
	return cap.Clone(), nil
}

// Update replaces content for an existing capability.
func (p *Provider) Update(caller string, cap domain.Capability) (domain.Capability, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Capability{}, ErrCallerRequired
	}
	if err := cap.Validate(); err != nil {
		p.recordFailure(caller, "capability.update", cap.ID, err)
		return domain.Capability{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.caps[cap.ID]; !exists {
		err := fmt.Errorf("%w: capability %q", ErrCapabilityNotFound, cap.ID)
		p.recordFailureLocked(caller, "capability.update", cap.ID, err)
		_ = p.saveLocked()
		return domain.Capability{}, err
	}
	p.caps[cap.ID] = cap.Clone()
	p.recordLocked(caller, "capability.update", cap.ID, CallSucceeded, "")
	if err := p.saveLocked(); err != nil {
		return domain.Capability{}, err
	}
	return cap.Clone(), nil
}

// Remove deletes a capability. Removing an unknown id is a recorded failure.
func (p *Provider) Remove(caller, id string) (domain.Capability, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Capability{}, ErrCallerRequired
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cap, exists := p.caps[id]
	if !exists {
		err := fmt.Errorf("%w: capability %q", ErrCapabilityNotFound, id)
		p.recordFailureLocked(caller, "capability.remove", id, err)
		_ = p.saveLocked()
		return domain.Capability{}, err
	}
	delete(p.caps, id)
	p.recordLocked(caller, "capability.remove", id, CallSucceeded, "")
	if err := p.saveLocked(); err != nil {
		return domain.Capability{}, err
	}
	return cap, nil
}

// Delay schedules an existing capability for a future launch time.
func (p *Provider) Delay(caller, id string, until time.Time) (domain.Capability, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Capability{}, ErrCallerRequired
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cap, exists := p.caps[id]
	if !exists {
		err := fmt.Errorf("%w: capability %q", ErrCapabilityNotFound, id)
		p.recordFailureLocked(caller, "capability.delay", id, err)
		_ = p.saveLocked()
		return domain.Capability{}, err
	}
	at := until.UTC()
	cap.AvailableAt = &at
	p.caps[id] = cap
	p.recordLocked(caller, "capability.delay", id, CallSucceeded, "")
	if err := p.saveLocked(); err != nil {
		return domain.Capability{}, err
	}
	return cap.Clone(), nil
}

// Invoke simulates a caller using a capability. A delayed resource is retained
// as pending rather than silently treated as available.
func (p *Provider) Invoke(caller, id, operation string) (CallRecord, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return CallRecord{}, ErrCallerRequired
	}
	if operation == "" {
		operation = "invoke"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cap, exists := p.caps[id]
	if !exists {
		err := fmt.Errorf("%w: capability %q", ErrCapabilityNotFound, id)
		p.recordFailureLocked(caller, operation, id, err)
		_ = p.saveLocked()
		return p.calls[len(p.calls)-1], err
	}
	if !cap.Available(p.now()) {
		err := fmt.Errorf("%w: capability %q until %s", ErrCapabilityDelayed,
			id, cap.AvailableAt.Format(time.RFC3339))
		rec := p.recordLocked(caller, operation, id, CallPending, err.Error())
		if saveErr := p.saveLocked(); saveErr != nil {
			return rec, saveErr
		}
		return rec, err
	}
	rec := p.recordLocked(caller, operation, id, CallSucceeded, "")
	if err := p.saveLocked(); err != nil {
		return rec, err
	}
	return rec, nil
}

// Calls returns call records in insertion order, optionally filtered by caller.
func (p *Provider) Calls(caller string, status CallStatus) []CallRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]CallRecord, 0, len(p.calls))
	for _, rec := range p.calls {
		if caller != "" && rec.Caller != caller {
			continue
		}
		if status != "" && rec.Status != status {
			continue
		}
		out = append(out, rec)
	}
	return out
}

func (p *Provider) recordFailure(caller, operation, id string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recordFailureLocked(caller, operation, id, err)
	_ = p.saveLocked()
}

func (p *Provider) recordFailureLocked(caller, operation, id string, err error) {
	p.recordLocked(caller, operation, id, CallFailed, err.Error())
}

func (p *Provider) recordLocked(caller, operation, id string, status CallStatus, message string) CallRecord {
	rec := CallRecord{
		ID:           fmt.Sprintf("call-%06d", p.nextCall),
		Caller:       caller,
		Operation:    operation,
		CapabilityID: id,
		Status:       status,
		Error:        message,
		At:           p.now().UTC(),
	}
	p.nextCall++
	p.calls = append(p.calls, rec)
	return rec
}

func (p *Provider) saveLocked() error {
	state := diskState{
		Capabilities: p.listLocked(),
		Calls:        p.calls,
		NextCallSeq:  p.nextCall,
	}
	return jsonfile.Write(p.path, state)
}

// listLocked returns capabilities for saving while the caller holds p.mu.
func (p *Provider) listLocked() []domain.Capability {
	ids := make([]string, 0, len(p.caps))
	for id := range p.caps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]domain.Capability, 0, len(ids))
	for _, id := range ids {
		out = append(out, p.caps[id].Clone())
	}
	return out
}
