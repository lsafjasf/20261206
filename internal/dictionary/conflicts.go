package dictionary

import (
	"fmt"
	"strings"

	"termsvc/internal/domain"
)

const (
	ConflictAbbreviation = "abbreviation-collision"
	ConflictSurface      = "shared-surface"
	ConflictTranslation  = "multi-translation"
)

// DetectConflicts scans all active (non-rejected) terms and reports
// cross-term contamination. A locked preferred translation resolves the
// translation conflict but surface collisions stay open until the surface is
// removed or a single owner remains.
func DetectConflicts(state *domain.MappingState) []domain.Conflict {
	active := make([]domain.Term, 0, len(state.Terms))
	for _, t := range state.Terms {
		if t.Status != domain.StatusRejected {
			active = append(active, t)
		}
	}

	owners := map[string][]domain.Term{}
	translations := map[string][]domain.Term{}
	for _, t := range active {
		for _, sf := range t.Surfaces() {
			key := strings.ToLower(strings.TrimSpace(sf))
			owners[key] = append(owners[key], t)
		}
		if t.Preferred != "" {
			translations[t.Preferred] = append(translations[t.Preferred], t)
		}
	}

	var conflicts []domain.Conflict
	idx := 0
	add := func(c domain.Conflict) {
		idx++
		c.ID = fmt.Sprintf("cf-%s-%s-%d", sanitize(state.LanguagePair), sanitize(state.Domain), idx)
		conflicts = append(conflicts, c)
	}

	for surface, terms := range owners {
		if len(terms) < 2 {
			continue
		}
		ids, options := summarize(terms)
		kind := ConflictSurface
		detail := "surface appears on multiple terms"
		for _, t := range terms {
			for _, ab := range t.Abbreviations {
				if strings.EqualFold(ab, surface) {
					kind = ConflictAbbreviation
					detail = "abbreviation collides with another term surface"
				}
			}
		}
		add(domain.Conflict{
			Kind:    kind,
			Surface: surface,
			TermIDs: ids,
			Options: options,
			Detail:  detail,
		})
	}

	for translation, terms := range translations {
		if len(terms) < 2 {
			continue
		}
		ids, _ := summarize(terms)
		add(domain.Conflict{
			Kind:     ConflictTranslation,
			TermIDs:  ids,
			Options:  []string{translation},
			Resolved: allLocked(terms),
			Detail:   "same target translation used by multiple source terms",
		})
	}

	return reconcileConflicts(state.Conflicts, conflicts)
}

func summarize(terms []domain.Term) ([]string, []string) {
	ids := make([]string, 0, len(terms))
	opts := map[string]bool{}
	for _, t := range terms {
		ids = append(ids, t.ID)
		if t.Preferred != "" {
			opts[t.Preferred] = true
		}
		for _, c := range t.Candidates {
			opts[c.Translation] = true
		}
	}
	options := make([]string, 0, len(opts))
	for o := range opts {
		options = append(options, o)
	}
	return ids, options
}

func allLocked(terms []domain.Term) bool {
	for _, t := range terms {
		if t.Status != domain.StatusLocked {
			return false
		}
	}
	return true
}

// reconcileConflicts preserves resolved flags and IDs of previously known
// conflicts when their signature still exists.
func reconcileConflicts(previous, current []domain.Conflict) []domain.Conflict {
	prevBySig := map[string]domain.Conflict{}
	for _, c := range previous {
		prevBySig[signature(c)] = c
	}
	for i, c := range current {
		if old, ok := prevBySig[signature(c)]; ok {
			c.ID = old.ID
			c.Resolved = old.Resolved || c.Resolved
			current[i] = c
		}
	}
	return current
}

func signature(c domain.Conflict) string {
	return c.Kind + "|" + strings.ToLower(c.Surface) + "|" + strings.Join(c.TermIDs, ",")
}

// activeConflicts is consumed by the recall engine.
func activeConflicts(state *domain.MappingState) []domain.Conflict {
	return state.Conflicts
}
