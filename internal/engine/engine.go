// Package engine is the domain service: it maintains the obligation graph,
// detects cycles, recomputes only affected obligations after contract
// revisions, enforces referential integrity on deletion, and records
// snapshots/rollback points as JSON.
package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"contractobligations/internal/domain"
	"contractobligations/internal/graph"
	"contractobligations/internal/store"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrConflict    = errors.New("conflict")
	ErrValidation  = errors.New("validation error")
	ErrDanglingRef = errors.New("dangling reference")
	ErrClauseInUse = errors.New("clause still referenced")
	ErrDuplicateID = errors.New("duplicate clause id")
)

type Engine struct {
	mu        sync.RWMutex
	store     *store.Store
	state     store.State
	interp    map[string][]domain.Interpretation
	snapshots []domain.SnapshotMeta
	clock     func() time.Time
}

func New(st *store.Store) (*Engine, error) {
	state, err := st.LoadState()
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	if state.Obligations == nil {
		state.Obligations = map[string]domain.ObligationView{}
	}
	interp, err := st.LoadInterpretations()
	if err != nil {
		return nil, fmt.Errorf("load interpretations: %w", err)
	}
	if interp == nil {
		interp = map[string][]domain.Interpretation{}
	}
	snaps, err := st.LoadSnapshots()
	if err != nil {
		return nil, fmt.Errorf("load snapshots: %w", err)
	}
	return &Engine{
		store:     st,
		state:     state,
		interp:    interp,
		snapshots: snaps,
		clock:     time.Now,
	}, nil
}

// RecomputeResult summarizes one mutation's incremental recomputation.
type RecomputeResult struct {
	Generation    int64             `json:"generation"`
	RecomputedIDs []string          `json:"recomputedIds"`
	Cycles        []graph.Cycle     `json:"cycles"`
	NewCycleIDs   [][]string        `json:"newCycleIds,omitempty"`
	Conflicts     []domain.Conflict `json:"conflicts,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
}

func (e *Engine) snapshotState() store.State {
	clauses := append([]domain.Clause(nil), e.state.Clauses...)
	contracts := append([]domain.Contract(nil), e.state.Contracts...)
	views := make(map[string]domain.ObligationView, len(e.state.Obligations))
	for k, v := range e.state.Obligations {
		views[k] = v
	}
	return store.State{
		Contracts:   contracts,
		Clauses:     clauses,
		Obligations: views,
		Conflicts:   append([]domain.Conflict(nil), e.state.Conflicts...),
		Cycles:      append([]json.RawMessage(nil), e.state.Cycles...),
		Generation:  e.state.Generation,
		UpdatedAt:   e.state.UpdatedAt,
	}
}

func (e *Engine) persistLocked() error {
	e.state.UpdatedAt = e.clock().UTC().Format(time.RFC3339)
	if err := e.store.SaveState(e.state); err != nil {
		return err
	}
	if err := e.store.SaveInterpretations(e.interp); err != nil {
		return err
	}
	return e.store.SaveSnapshots(e.snapshots)
}

func buildGraph(clauses []domain.Clause) *graph.Graph {
	g := graph.New()
	for _, c := range clauses {
		g.AddNode(c.ID)
	}
	for _, c := range clauses {
		for _, ref := range c.RefIDs {
			g.AddEdge(c.ID, ref, graph.EdgeReference)
		}
		for _, ex := range c.ExceptIDs {
			g.AddEdge(c.ID, ex, graph.EdgeException)
		}
	}
	return g
}

func (e *Engine) clauseByID(id string) (domain.Clause, bool) {
	for _, c := range e.state.Clauses {
		if c.ID == id {
			return c, true
		}
	}
	return domain.Clause{}, false
}

func (e *Engine) contractByID(id string) (domain.Contract, bool) {
	for _, c := range e.state.Contracts {
		if c.ID == id {
			return c, true
		}
	}
	for _, c := range e.state.Clauses {
		if c.ContractID == id {
			return domain.Contract{ID: id}, true
		}
	}
	return domain.Contract{}, false
}

// FullRecompute rebuilds every derived view. Used at startup and after
// rollback; normal mutations use RecomputeAffected.
func (e *Engine) FullRecompute() RecomputeResult {
	e.mu.Lock()
	defer e.mu.Unlock()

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
		e.state.Obligations[id] = e.deriveView(c, cyclic, e.state.Generation+1)
	}
	e.state.Generation++
	e.state.Conflicts = e.collectConflicts(cyclic, e.state.Generation)

	result := RecomputeResult{
		Generation:    e.state.Generation,
		RecomputedIDs: ids,
		Cycles:        cycles,
		Conflicts:     append([]domain.Conflict(nil), e.state.Conflicts...),
	}
	return result
}

func marshalCycles(cycles []graph.Cycle) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(cycles))
	for _, cy := range cycles {
		data, err := json.Marshal(cy)
		if err != nil {
			continue
		}
		out = append(out, data)
	}
	return out
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixNano(), hex.EncodeToString(b))
}
