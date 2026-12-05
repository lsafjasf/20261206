package engine

import (
	"encoding/json"
	"fmt"
	"sort"

	"contractobligations/internal/domain"
	"contractobligations/internal/extract"
)

// ObligationView returns one derived obligation with its provenance.
func (e *Engine) ObligationView(clauseID string) (domain.ObligationView, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	view, ok := e.state.Obligations[clauseID]
	if !ok {
		return domain.ObligationView{}, fmt.Errorf("%w: obligation %q", ErrNotFound, clauseID)
	}
	return view, nil
}

// Obligations returns all derived views sorted by clause ID.
func (e *Engine) Obligations(contractID string) []domain.ObligationView {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]domain.ObligationView, 0, len(e.state.Obligations))
	for _, view := range e.state.Obligations {
		if contractID != "" && view.ContractID != contractID {
			continue
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClauseID < out[j].ClauseID })
	return out
}

func (e *Engine) Clauses(contractID string) []domain.Clause {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]domain.Clause, 0, len(e.state.Clauses))
	for _, c := range e.state.Clauses {
		if contractID != "" && c.ContractID != contractID {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (e *Engine) Contracts() []domain.Contract {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := append([]domain.Contract(nil), e.state.Contracts...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (e *Engine) Conflicts() []domain.Conflict {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return append([]domain.Conflict(nil), e.state.Conflicts...)
}

// CurrentCycles re-reads the stored cycle descriptions.
func (e *Engine) CurrentCycles() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]string, 0, len(e.state.Cycles))
	for _, raw := range e.state.Cycles {
		out = append(out, string(raw))
	}
	return out
}

// ExtractionReport runs the local mock extractor over one clause.
func (e *Engine) ExtractionReport(clauseID string) (extract.ExtractionReport, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	c, ok := e.clauseByID(clauseID)
	if !ok {
		return extract.ExtractionReport{}, fmt.Errorf("%w: clause %q", ErrNotFound, clauseID)
	}
	return extract.Extract(c), nil
}

// ExtractionBatch runs the mock extractor over all clauses (or one contract).
func (e *Engine) ExtractionBatch(contractID string) []extract.ExtractionReport {
	e.mu.RLock()
	defer e.mu.RUnlock()
	clauses := make([]domain.Clause, 0, len(e.state.Clauses))
	for _, c := range e.state.Clauses {
		if contractID == "" || c.ContractID == contractID {
			clauses = append(clauses, c)
		}
	}
	return extract.ExtractBatch(clauses)
}

// AddInterpretation appends a human explanation for a clause and refreshes the
// obligation view so the presentation includes it immediately.
func (e *Engine) AddInterpretation(clauseID, author, text string) (domain.Interpretation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	c, ok := e.clauseByID(clauseID)
	if !ok {
		return domain.Interpretation{}, fmt.Errorf("%w: clause %q", ErrNotFound, clauseID)
	}
	if author == "" || text == "" {
		return domain.Interpretation{}, fmt.Errorf("%w: author and text are required", ErrValidation)
	}
	interp := domain.Interpretation{
		ClauseID:  clauseID,
		Author:    author,
		Text:      text,
		CreatedAt: e.clock().UTC(),
	}
	e.interp[clauseID] = append(e.interp[clauseID], interp)

	if c.Kind == domain.KindObligation {
		cyclic := map[string]bool{}
		for _, raw := range e.state.Cycles {
			var cy struct {
				Nodes []string `json:"nodes"`
			}
			if err := json.Unmarshal(raw, &cy); err == nil {
				for _, id := range cy.Nodes {
					cyclic[id] = true
				}
			}
		}
		e.state.Generation++
		e.state.Obligations[clauseID] = e.deriveView(c, cyclic, e.state.Generation)
	}
	if err := e.persistLocked(); err != nil {
		return domain.Interpretation{}, err
	}
	return interp, nil
}

func (e *Engine) Interpretations(clauseID string) []domain.Interpretation {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if clauseID != "" {
		return append([]domain.Interpretation(nil), e.interp[clauseID]...)
	}
	all := []domain.Interpretation{}
	for _, list := range e.interp {
		all = append(all, list...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].ClauseID != all[j].ClauseID {
			return all[i].ClauseID < all[j].ClauseID
		}
		return all[i].CreatedAt.Before(all[j].CreatedAt)
	})
	return all
}
