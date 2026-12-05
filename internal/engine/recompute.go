package engine

import (
	"sort"

	"contractobligations/internal/domain"
	"contractobligations/internal/extract"
)

// exceptionsTargeting returns exception clauses whose ExceptIDs contain
// targetID, sorted by ID for deterministic processing.
func (e *Engine) exceptionsTargeting(targetID string) []domain.Clause {
	out := []domain.Clause{}
	for _, c := range e.state.Clauses {
		if c.Kind != domain.KindException {
			continue
		}
		for _, id := range c.ExceptIDs {
			if id == targetID {
				out = append(out, c)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortedStringSet(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func (e *Engine) latestInterpretation(clauseID string) string {
	history := e.interp[clauseID]
	if len(history) == 0 {
		return ""
	}
	return history[len(history)-1].Text
}

// deriveView computes one obligation view from the current clause set.
func (e *Engine) deriveView(c domain.Clause, cyclic map[string]bool, generation int64) domain.ObligationView {
	report := extract.Extract(c)

	exceptionClauses := e.exceptionsTargeting(c.ID)
	exceptionIDs := make([]string, 0, len(exceptionClauses))
	overridden := []string{}
	var viewConflicts []domain.Conflict
	effectiveWinners := map[int][]string{}

	for _, ex := range exceptionClauses {
		exceptionIDs = append(exceptionIDs, ex.ID)
		switch {
		case ex.Priority > c.Priority:
			effectiveWinners[ex.Priority] = append(effectiveWinners[ex.Priority], ex.ID)
		case ex.Priority == c.Priority:
			viewConflicts = append(viewConflicts, domain.Conflict{
				TargetID:      c.ID,
				Reason:        "exception clause " + ex.ID + " has equal priority; precedence undecidable",
				CompetitorIDs: []string{ex.ID, c.ID},
				Sources:       []domain.Provenance{ex.Source, c.Source},
			})
		default:
			overridden = append(overridden, ex.ID)
		}
	}

	// Two or more effective exceptions sharing the same highest priority
	// cannot be ordered against each other.
	winnerPriorities := make([]int, 0, len(effectiveWinners))
	for p := range effectiveWinners {
		winnerPriorities = append(winnerPriorities, p)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(winnerPriorities)))
	excepted := false
	if len(winnerPriorities) > 0 {
		top := winnerPriorities[0]
		excepted = true
		winners := effectiveWinners[top]
		if len(winners) > 1 {
			sources := make([]domain.Provenance, 0, len(winners))
			for _, id := range winners {
				if ex, ok := e.clauseByID(id); ok {
					sources = append(sources, ex.Source)
				}
			}
			viewConflicts = append(viewConflicts, domain.Conflict{
				TargetID:      c.ID,
				Reason:        "multiple equal-priority exceptions compete for precedence",
				CompetitorIDs: sortedStringSet(winners),
				Sources:       sources,
			})
		}
	}

	status := domain.StatusActive
	if excepted {
		status = domain.StatusExcepted
	}
	if len(viewConflicts) > 0 {
		status = domain.StatusConflicted
	}
	if cyclic[c.ID] {
		status = domain.StatusCyclic
	}

	sources := []domain.Provenance{c.Source}
	for _, id := range sortedStringSet(append(append([]string{}, c.RefIDs...), exceptionIDs...)) {
		if ref, ok := e.clauseByID(id); ok {
			sources = append(sources, ref.Source)
		}
	}

	return domain.ObligationView{
		ClauseID:               c.ID,
		ContractID:             c.ContractID,
		Version:                c.Version,
		Text:                   c.Text,
		Priority:               c.Priority,
		Status:                 status,
		Ambiguous:              report.Ambiguous,
		AmbiguityReasons:       report.AmbiguityReasons,
		RefIDs:                 sortedStringSet(c.RefIDs),
		ExceptionIDs:           sortedStringSet(exceptionIDs),
		OverriddenExceptionIDs: sortedStringSet(overridden),
		Sources:                sources,
		Conflicts:              viewConflicts,
		Interpretation:         e.latestInterpretation(c.ID),
		RecomputeGeneration:    generation,
	}
}

// collectConflicts flattens every per-obligation conflict into one report.
func (e *Engine) collectConflicts(cyclic map[string]bool, generation int64) []domain.Conflict {
	all := []domain.Conflict{}
	ids := make([]string, 0)
	for _, c := range e.state.Clauses {
		if c.Kind == domain.KindObligation {
			ids = append(ids, c.ID)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		c, _ := e.clauseByID(id)
		view := e.deriveView(c, cyclic, generation)
		all = append(all, view.Conflicts...)
	}
	return all
}
