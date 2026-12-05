package engine

import (
	"fmt"
	"sort"

	"reviewd/internal/model"
)

// detectConflictsLocked regroups active latest-version rules by fragment
// and rebuilds the conflict set. Callers must hold e.mu.
func (e *Engine) detectConflictsLocked() {
	byFragment := map[string][]model.Rule{}
	for _, versions := range e.rules {
		latest := versions[len(versions)-1]
		if latest.Status != "active" {
			continue
		}
		byFragment[latest.Fragment] = append(byFragment[latest.Fragment], latest)
	}
	e.conflicts = map[string]*model.Conflict{}
	for fragment, rules := range byFragment {
		if len(rules) < 2 {
			continue
		}
		sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
		levels := map[model.Level]bool{}
		versions := make([]model.RuleVersion, 0, len(rules))
		for _, r := range rules {
			levels[r.Level] = true
			versions = append(versions, model.RuleVersion{RuleID: r.ID, Version: r.Version})
		}
		kind := model.ConflictDuplicate
		if len(levels) > 1 {
			kind = model.ConflictContradiction
		}
		id := fmt.Sprintf("conflict-%s", fragment)
		c := &model.Conflict{
			ID:           id,
			Kind:         kind,
			Fragment:     fragment,
			RuleVersions: versions,
			Status:       "open",
		}
		for _, r := range rules {
			c.Evidence = append(c.Evidence, model.Evidence{
				Source:     fmt.Sprintf("%s@v%d", r.ID, r.Version),
				Detail:     fmt.Sprintf("fragment %q graded %s at threshold %.2f", fragment, r.Level, r.Threshold),
				Observable: true,
			})
		}
		e.conflicts[id] = c
	}
	e.attachSamplesLocked()
	e.markUnobservableLocked()
}

// attachSamplesLocked links samples whose reviews hit conflicting rules.
func (e *Engine) attachSamplesLocked() {
	for _, c := range e.conflicts {
		inConflict := map[string]bool{}
		for _, rv := range c.RuleVersions {
			inConflict[rv.RuleID] = true
		}
		seen := map[string]bool{}
		c.SampleIDs = c.SampleIDs[:0]
		for _, s := range e.samples {
			for _, rev := range s.Reviews {
				if inConflict[rev.RuleID] && !seen[s.ID] {
					seen[s.ID] = true
					c.SampleIDs = append(c.SampleIDs, s.ID)
				}
			}
		}
		sort.Strings(c.SampleIDs)
	}
}

// markUnobservableLocked flags conflicts whose evidence cannot be
// observed in any affected sample's reviews (no reference recorded).
func (e *Engine) markUnobservableLocked() {
	for _, c := range e.conflicts {
		if c.Kind == model.ConflictContradiction {
			continue
		}
		observed := false
		for _, sid := range c.SampleIDs {
			for _, rev := range e.samples[sid].Reviews {
				if rev.Reference != "" {
					observed = true
				}
			}
		}
		if len(c.SampleIDs) > 0 && !observed {
			c.Kind = model.ConflictUnobservable
			c.Evidence = append(c.Evidence, model.Evidence{
				Source:     "engine",
				Detail:     "no observable reference in affected samples",
				Observable: false,
			})
		}
	}
}

// Conflicts returns all conflicts, optionally filtered to those whose
// rule versions include the given rule ID and version.
func (e *Engine) Conflicts(ruleID string, version int) []model.Conflict {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.Conflict, 0)
	for _, c := range e.conflicts {
		if ruleID == "" {
			out = append(out, *c)
			continue
		}
		for _, rv := range c.RuleVersions {
			if rv.RuleID == ruleID && (version <= 0 || rv.Version == version) {
				out = append(out, *c)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ConflictView pairs a conflict with its evidence and affected samples
// so the API can present them side by side.
type ConflictView struct {
	Conflict model.Conflict   `json:"conflict"`
	Evidence []model.Evidence `json:"evidence"`
	Samples  []model.Sample   `json:"samples"`
}

// ConflictView returns one conflict with evidence and samples side by side.
func (e *Engine) ConflictView(id string) (ConflictView, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	c, ok := e.conflicts[id]
	if !ok {
		return ConflictView{}, ErrConflictNotFound
	}
	view := ConflictView{Conflict: *c, Evidence: c.Evidence}
	for _, sid := range c.SampleIDs {
		if s, ok := e.samples[sid]; ok {
			view.Samples = append(view.Samples, *s)
		}
	}
	return view, nil
}
