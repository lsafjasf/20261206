package engine

import (
	"fmt"
	"sort"
	"strings"

	"contractobligations/internal/domain"
	"contractobligations/internal/graph"
)

// ClauseInput is the externally supplied clause payload. Version and
// timestamps are assigned by the engine.
type ClauseInput struct {
	ID         string            `json:"id"`
	ContractID string            `json:"contractId"`
	Kind       domain.ClauseKind `json:"kind"`
	Text       string            `json:"text"`
	Priority   int               `json:"priority"`
	RefIDs     []string          `json:"refIds"`
	ExceptIDs  []string          `json:"exceptIds"`
	Source     domain.Provenance `json:"source"`
}

func (e *Engine) validateClause(in ClauseInput, ignoreID string) error {
	if strings.TrimSpace(in.ID) == "" {
		return fmt.Errorf("%w: clause id is required", ErrValidation)
	}
	if strings.TrimSpace(in.ContractID) == "" {
		return fmt.Errorf("%w: contractId is required", ErrValidation)
	}
	switch in.Kind {
	case domain.KindObligation, domain.KindException, domain.KindDefinition:
	default:
		return fmt.Errorf("%w: unknown clause kind %q", ErrValidation, in.Kind)
	}
	if _, ok := e.contractByID(in.ContractID); !ok {
		return fmt.Errorf("%w: contract %q does not exist", ErrValidation, in.ContractID)
	}
	known := map[string]bool{}
	for _, c := range e.state.Clauses {
		known[c.ID] = true
	}
	for _, id := range append(append([]string{}, in.RefIDs...), in.ExceptIDs...) {
		if !known[id] {
			return fmt.Errorf("%w: clause %q refers to unknown clause %q", ErrDanglingRef, in.ID, id)
		}
	}
	if ignoreID == "" && known[in.ID] {
		return fmt.Errorf("%w: clause %q already exists", ErrDuplicateID, in.ID)
	}
	return nil
}

func cycleKey(cy graph.Cycle) string { return strings.Join(cy.Nodes, "|") }

func (e *Engine) cycleWarnings(cycles []graph.Cycle) []string {
	warnings := make([]string, 0, len(cycles))
	for _, cy := range cycles {
		warnings = append(warnings,
			fmt.Sprintf("circular reference detected among clauses: %s", strings.Join(cy.Nodes, " -> ")))
	}
	return warnings
}

// CreateContract registers a new contract version container.
func (e *Engine) CreateContract(c domain.Contract) (domain.Contract, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if strings.TrimSpace(c.ID) == "" {
		return domain.Contract{}, fmt.Errorf("%w: contract id is required", ErrValidation)
	}
	for _, existing := range e.state.Contracts {
		if existing.ID == c.ID {
			return domain.Contract{}, fmt.Errorf("%w: contract %q already exists", ErrConflict, c.ID)
		}
	}
	if c.Version == "" {
		c.Version = "1"
	}
	c.CreatedAt = e.clock().UTC()
	e.state.Contracts = append(e.state.Contracts, c)
	if err := e.persistLocked(); err != nil {
		return domain.Contract{}, err
	}
	return c, nil
}

// AddClause creates a clause at version 1 and recomputes only the obligations
// reachable from it.
func (e *Engine) AddClause(in ClauseInput) (domain.Clause, RecomputeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.validateClause(in, ""); err != nil {
		return domain.Clause{}, RecomputeResult{}, err
	}

	oldGraph := buildGraph(e.state.Clauses)
	oldCycleKeys := map[string]bool{}
	for _, cy := range oldGraph.DetectCycles() {
		oldCycleKeys[cycleKey(cy)] = true
	}

	now := e.clock().UTC()
	clause := domain.Clause{
		ID:         in.ID,
		ContractID: in.ContractID,
		Version:    1,
		Kind:       in.Kind,
		Text:       in.Text,
		Priority:   in.Priority,
		RefIDs:     sortedStringSet(in.RefIDs),
		ExceptIDs:  sortedStringSet(in.ExceptIDs),
		Source:     in.Source,
		UpdatedAt:  now,
	}
	e.state.Clauses = append(e.state.Clauses, clause)

	result := e.recomputeAffectedLocked(clause.ID, oldGraph, oldCycleKeys)
	if err := e.persistLocked(); err != nil {
		return domain.Clause{}, RecomputeResult{}, err
	}
	return clause, result, nil
}

// UpdateClause bumps the clause version and recomputes only obligations
// affected by the changed edges. Cycle detection always re-runs.
func (e *Engine) UpdateClause(id string, in ClauseInput) (domain.Clause, RecomputeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	existing, ok := e.clauseByID(id)
	if !ok {
		return domain.Clause{}, RecomputeResult{}, fmt.Errorf("%w: clause %q", ErrNotFound, id)
	}
	in.ID = id
	if in.ContractID == "" {
		in.ContractID = existing.ContractID
	}
	if in.Kind == "" {
		in.Kind = existing.Kind
	}
	if err := e.validateClause(in, id); err != nil {
		return domain.Clause{}, RecomputeResult{}, err
	}

	oldGraph := buildGraph(e.state.Clauses)
	oldCycleKeys := map[string]bool{}
	for _, cy := range oldGraph.DetectCycles() {
		oldCycleKeys[cycleKey(cy)] = true
	}

	updated := domain.Clause{
		ID:         id,
		ContractID: in.ContractID,
		Version:    existing.Version + 1,
		Kind:       in.Kind,
		Text:       in.Text,
		Priority:   in.Priority,
		RefIDs:     sortedStringSet(in.RefIDs),
		ExceptIDs:  sortedStringSet(in.ExceptIDs),
		Source:     in.Source,
		UpdatedAt:  e.clock().UTC(),
	}
	for i := range e.state.Clauses {
		if e.state.Clauses[i].ID == id {
			e.state.Clauses[i] = updated
			break
		}
	}

	result := e.recomputeAffectedLocked(id, oldGraph, oldCycleKeys)
	if err := e.persistLocked(); err != nil {
		return domain.Clause{}, RecomputeResult{}, err
	}
	return updated, result, nil
}

// DeleteClause refuses when other clauses still reference or except it, so
// deletion can never leave a dangling effective reference.
func (e *Engine) DeleteClause(id string) (RecomputeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if _, ok := e.clauseByID(id); !ok {
		return RecomputeResult{}, fmt.Errorf("%w: clause %q", ErrNotFound, id)
	}
	referrers := []string{}
	for _, c := range e.state.Clauses {
		if c.ID == id {
			continue
		}
		for _, ref := range c.RefIDs {
			if ref == id {
				referrers = append(referrers, c.ID)
			}
		}
		for _, ex := range c.ExceptIDs {
			if ex == id {
				referrers = append(referrers, c.ID)
			}
		}
	}
	if len(referrers) > 0 {
		return RecomputeResult{}, fmt.Errorf("%w: clause %q is still referenced by %s; remove those references first",
			ErrClauseInUse, id, strings.Join(sortedStringSet(referrers), ", "))
	}

	oldGraph := buildGraph(e.state.Clauses)
	oldCycleKeys := map[string]bool{}
	for _, cy := range oldGraph.DetectCycles() {
		oldCycleKeys[cycleKey(cy)] = true
	}

	kept := e.state.Clauses[:0:0]
	for _, c := range e.state.Clauses {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	e.state.Clauses = kept
	delete(e.state.Obligations, id)

	result := e.recomputeAffectedLocked(id, oldGraph, oldCycleKeys)
	if err := e.persistLocked(); err != nil {
		return RecomputeResult{}, err
	}
	return result, nil
}

// recomputeAffectedLocked re-runs cycle detection on the new graph and
// recomputes only obligation views whose dependency neighborhood changed.
func (e *Engine) recomputeAffectedLocked(changedID string, oldGraph *graph.Graph, oldCycleKeys map[string]bool) RecomputeResult {
	newGraph := buildGraph(e.state.Clauses)
	cycles := newGraph.DetectCycles()
	cyclic := map[string]bool{}
	for _, cy := range cycles {
		for _, id := range cy.Nodes {
			cyclic[id] = true
		}
	}
	e.state.Cycles = marshalCycles(cycles)

	// A node is affected when it could reach the changed clause or when the
	// changed clause can reach it (e.g. a new exception targeting another
	// obligation), in either the old or the new graph.
	affected := map[string]bool{}
	for id := range oldGraph.ReverseReachability(changedID) {
		affected[id] = true
	}
	for id := range newGraph.ReverseReachability(changedID) {
		affected[id] = true
	}
	for id := range oldGraph.Reachability(changedID) {
		affected[id] = true
	}
	for id := range newGraph.Reachability(changedID) {
		affected[id] = true
	}
	affected[changedID] = true

	e.state.Generation++
	gen := e.state.Generation
	recomputed := []string{}
	for id := range affected {
		c, ok := e.clauseByID(id)
		if !ok {
			delete(e.state.Obligations, id)
			continue
		}
		if c.Kind == domain.KindObligation {
			e.state.Obligations[id] = e.deriveView(c, cyclic, gen)
			recomputed = append(recomputed, id)
		}
	}
	// Every cyclic obligation must be re-derived even if not adjacent to the
	// mutation, so re-detection always refreshes their status.
	for id := range cyclic {
		if c, ok := e.clauseByID(id); ok && c.Kind == domain.KindObligation {
			if _, done := e.state.Obligations[id]; !done || e.state.Obligations[id].Status != domain.StatusCyclic {
				e.state.Obligations[id] = e.deriveView(c, cyclic, gen)
			}
			recomputed = append(recomputed, id)
		}
	}
	sort.Strings(recomputed)
	recomputed = sortedStringSet(recomputed)

	e.state.Conflicts = e.collectConflicts(cyclic, gen)

	newCycleIDs := [][]string{}
	for _, cy := range cycles {
		if !oldCycleKeys[cycleKey(cy)] {
			newCycleIDs = append(newCycleIDs, cy.Nodes)
		}
	}

	return RecomputeResult{
		Generation:    gen,
		RecomputedIDs: recomputed,
		Cycles:        cycles,
		NewCycleIDs:   newCycleIDs,
		Conflicts:     append([]domain.Conflict(nil), e.state.Conflicts...),
		Warnings:      e.cycleWarnings(cycles),
	}
}
