package engine

import (
	"fmt"
	"sort"

	"contractobligations/internal/domain"
)

// CreateSnapshot stores a full JSON rollback point of the current state.
func (e *Engine) CreateSnapshot(label string) (domain.SnapshotMeta, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	id := newID("snap")
	copy := e.snapshotState()
	checksum, file, err := e.store.SaveSnapshot(id, copy)
	if err != nil {
		return domain.SnapshotMeta{}, err
	}
	meta := domain.SnapshotMeta{
		ID:         id,
		Label:      label,
		CreatedAt:  e.clock().UTC(),
		Generation: e.state.Generation,
		SHA256:     checksum,
		File:       file,
	}
	e.snapshots = append(e.snapshots, meta)
	if err := e.persistLocked(); err != nil {
		return domain.SnapshotMeta{}, err
	}
	return meta, nil
}

// ListSnapshots returns rollback points newest-first.
func (e *Engine) ListSnapshots() []domain.SnapshotMeta {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := append([]domain.SnapshotMeta(nil), e.snapshots...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Rollback restores a snapshot after first saving the current state as a
// safety rollback point. The checksum recorded at snapshot time is verified.
func (e *Engine) Rollback(snapshotID string) (domain.SnapshotMeta, RecomputeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var target domain.SnapshotMeta
	found := false
	for _, meta := range e.snapshots {
		if meta.ID == snapshotID {
			target = meta
			found = true
			break
		}
	}
	if !found {
		return domain.SnapshotMeta{}, RecomputeResult{}, fmt.Errorf("%w: snapshot %q", ErrNotFound, snapshotID)
	}

	restored, err := e.store.LoadSnapshot(target)
	if err != nil {
		return domain.SnapshotMeta{}, RecomputeResult{}, err
	}

	safetyID := newID("snap")
	safetyState := e.snapshotState()
	checksum, file, err := e.store.SaveSnapshot(safetyID, safetyState)
	if err != nil {
		return domain.SnapshotMeta{}, RecomputeResult{}, err
	}
	safety := domain.SnapshotMeta{
		ID:         safetyID,
		Label:      "auto-safety-point-before-rollback-" + snapshotID,
		CreatedAt:  e.clock().UTC(),
		Generation: e.state.Generation,
		SHA256:     checksum,
		File:       file,
	}
	e.snapshots = append(e.snapshots, safety)

	e.state = restored
	if e.state.Obligations == nil {
		e.state.Obligations = map[string]domain.ObligationView{}
	}

	g := buildGraph(e.state.Clauses)
	cycles := g.DetectCycles()
	cyclic := map[string]bool{}
	for _, cy := range cycles {
		for _, id := range cy.Nodes {
			cyclic[id] = true
		}
	}
	e.state.Cycles = marshalCycles(cycles)

	ids := make([]string, 0)
	for _, c := range e.state.Clauses {
		if c.Kind == domain.KindObligation {
			ids = append(ids, c.ID)
		}
	}
	sort.Strings(ids)
	e.state.Obligations = map[string]domain.ObligationView{}
	for _, id := range ids {
		c, _ := e.clauseByID(id)
		e.state.Obligations[id] = e.deriveView(c, cyclic, e.state.Generation)
	}
	e.state.Conflicts = e.collectConflicts(cyclic, e.state.Generation)

	result := RecomputeResult{
		Generation:    e.state.Generation,
		RecomputedIDs: ids,
		Cycles:        cycles,
		Conflicts:     append([]domain.Conflict(nil), e.state.Conflicts...),
	}
	if err := e.persistLocked(); err != nil {
		return domain.SnapshotMeta{}, RecomputeResult{}, err
	}
	return safety, result, nil
}
