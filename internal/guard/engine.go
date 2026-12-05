// Package guard continuously compares the persisted startup snapshot with the
// current local capability provider and enforces a read-only write gate while
// any difference lacks manual confirmation.
package guard

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/mock"
	"runtimeguard/internal/store"
)

// Engine coordinates the scanner, plans, batches, and the write gate.
type Engine struct {
	mu              sync.Mutex
	provider        *mock.Provider
	store           *store.Store
	baseline        domain.Snapshot
	changes         map[string]*domain.Change
	fingerprintToID map[string]string
	plans           map[string]*domain.Plan
	nextChange      int
	nextPlan        int
	lastCompared    time.Time
	now             func() time.Time
}

// ScanReport describes one comparison pass without hiding anomalies.
type ScanReport struct {
	NewChanges        []domain.Change  `json:"new_changes"`
	ResolvedChangeIDs []string         `json:"resolved_change_ids,omitempty"`
	MarkedStepIDs     []string         `json:"marked_step_ids,omitempty"`
	BatchID           string           `json:"batch_id,omitempty"`
	Gate              domain.WriteGate `json:"write_gate"`
	ComparedAt        time.Time        `json:"compared_at"`
}

// CapabilityView is the anomaly-preserving read model for capabilities.
type CapabilityView struct {
	Baseline   domain.Snapshot     `json:"baseline"`
	Current    []domain.Capability `json:"current"`
	Changes    []domain.Change     `json:"changes"`
	WriteGate  domain.WriteGate    `json:"write_gate"`
	ComparedAt time.Time           `json:"compared_at"`
}

// NewEngine loads or initializes durable state and performs an immediate scan.
func NewEngine(provider *mock.Provider, st *store.Store) (*Engine, error) {
	now := time.Now
	e := &Engine{
		provider:        provider,
		store:           st,
		changes:         map[string]*domain.Change{},
		fingerprintToID: map[string]string{},
		plans:           map[string]*domain.Plan{},
		nextChange:      1,
		nextPlan:        1,
		now:             now,
	}
	state, found, err := st.LoadState()
	if err != nil {
		return nil, err
	}
	if found && state.Baseline.ID != "" {
		e.baseline = state.Baseline
		e.nextChange = max(1, state.NextChangeSeq)
		for i := range state.Changes {
			change := state.Changes[i].Clone()
			if change.Fingerprint == "" {
				change.Fingerprint = changeFingerprint(change)
			}
			e.changes[change.ID] = &change
			e.fingerprintToID[change.Fingerprint] = change.ID
			e.nextChange = max(e.nextChange, numericSuffix(change.ID)+1)
		}
		for i := range state.Plans {
			plan := state.Plans[i].Clone()
			e.plans[plan.ID] = &plan
			e.nextPlan = max(e.nextPlan, numericSuffix(plan.ID)+1)
		}
	} else {
		e.baseline = domain.NewSnapshot(provider.List(), now().UTC(), 1)
		e.lastCompared = e.baseline.CapturedAt
		if err := e.persistLocked(now()); err != nil {
			return nil, err
		}
	}
	if _, err := e.scanLocked(now()); err != nil {
		return nil, err
	}
	return e, nil
}

// StartScanner runs comparisons until ctx is cancelled.
func (e *Engine) StartScanner(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = e.Scan()
		}
	}
}

// Scan performs one comparison pass. Scans are allowed while the gate is
// closed because they only persist anomalies and mark stale steps.
func (e *Engine) Scan() (ScanReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.scanLocked(e.now())
}

func (e *Engine) scanLocked(now time.Time) (ScanReport, error) {
	current := e.provider.List()
	diffs := compareSnapshots(e.baseline, current, now)
	currentFingerprints := make(map[string]bool, len(diffs))
	for _, diff := range diffs {
		currentFingerprints[diff.Fingerprint] = true
	}

	resolved := make([]string, 0)
	for id, change := range e.changes {
		if currentFingerprints[change.Fingerprint] {
			continue
		}
		delete(e.changes, id)
		delete(e.fingerprintToID, change.Fingerprint)
		e.clearReconfirmationLocked(id)
		resolved = append(resolved, id)
	}

	newChanges := make([]domain.Change, 0)
	oldResults := make([]domain.OldResult, 0)
	markedSteps := make([]string, 0)
	for i := range diffs {
		diff := diffs[i]
		if existingID, ok := e.fingerprintToID[diff.Fingerprint]; ok {
			if existing := e.changes[existingID]; existing != nil {
				existing.LastSeenAt = now.UTC()
			}
			continue
		}
		diff.ID, e.nextChange = nextID("change", e.nextChange)
		diff.Fingerprint = changeFingerprint(diff)
		e.changes[diff.ID] = &diff
		e.fingerprintToID[diff.Fingerprint] = diff.ID
		newChanges = append(newChanges, diff.Clone())
		results, marked := e.markAffectedStepsLocked(diff, now)
		oldResults = append(oldResults, results...)
		markedSteps = append(markedSteps, marked...)
	}

	e.lastCompared = now.UTC()
	report := ScanReport{
		NewChanges: newChanges, ResolvedChangeIDs: resolved,
		MarkedStepIDs: markedSteps, Gate: e.gateLocked(), ComparedAt: e.lastCompared,
	}
	if len(newChanges) > 0 {
		batch := e.store.NewBatch("capability_scan", "system:capability-scan", now, report.Gate)
		batch.Changes = newChanges
		batch.OldResults = oldResults
		if err := e.store.AppendBatch(batch); err != nil {
			return report, err
		}
		report.BatchID = batch.ID
	}
	if len(newChanges) > 0 || len(resolved) > 0 {
		if err := e.persistLocked(now); err != nil {
			return report, err
		}
	}
	return report, nil
}

// Gate returns the current write gate without causing any write.
func (e *Engine) Gate() domain.WriteGate {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.gateLocked()
}

// Changes returns every active anomaly, including confirmed ones.
func (e *Engine) Changes() []domain.Change {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.changeListLocked()
}

// CapabilityView returns the baseline, current resources, anomalies, and gate.
func (e *Engine) CapabilityView() CapabilityView {
	e.mu.Lock()
	defer e.mu.Unlock()
	return CapabilityView{
		Baseline: e.baseline, Current: e.provider.List(), Changes: e.changeListLocked(),
		WriteGate: e.gateLocked(), ComparedAt: e.lastCompared,
	}
}

func (e *Engine) gateLocked() domain.WriteGate {
	pending := make([]string, 0)
	for _, change := range e.changes {
		if !change.Confirmed {
			pending = append(pending, change.ID)
		}
	}
	sort.Strings(pending)
	if len(pending) == 0 {
		return domain.WriteGate{}
	}
	return domain.WriteGate{
		Paused: true, UnconfirmedChangeIDs: pending,
		Reason: "runtime capability changes require manual confirmation before any plan write",
	}
}

func (e *Engine) changeListLocked() []domain.Change {
	out := make([]domain.Change, 0, len(e.changes))
	for _, change := range e.changes {
		out = append(out, change.Clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (e *Engine) persistLocked(now time.Time) error {
	changes := e.changeListLocked()
	plans := make([]domain.Plan, 0, len(e.plans))
	for _, plan := range e.plans {
		plans = append(plans, plan.Clone())
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].ID < plans[j].ID })
	return e.store.SaveState(domain.State{
		Baseline: e.baseline, Changes: changes, Plans: plans,
		NextChangeSeq: e.nextChange, UpdatedAt: now.UTC(),
	})
}

func nextID(prefix string, seq int) (string, int) {
	return fmt.Sprintf("%s-%06d", prefix, seq), seq + 1
}

func numericSuffix(id string) int {
	idx := strings.LastIndex(id, "-")
	if idx < 0 {
		return 0
	}
	n, _ := strconv.Atoi(id[idx+1:])
	return n
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
