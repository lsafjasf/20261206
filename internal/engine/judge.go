package engine

import (
	"sort"
	"time"

	"reviewd/internal/model"
)

// conflictingRuleLocked reports whether the rule is part of an open
// conflict. Callers must hold e.mu.
func (e *Engine) conflictingRuleLocked(ruleID string) bool {
	for _, c := range e.conflicts {
		if c.Status != "open" {
			continue
		}
		for _, rv := range c.RuleVersions {
			if rv.RuleID == ruleID {
				return true
			}
		}
	}
	return false
}

// judgeLocked converts one review into a judgment. Reviews governed by
// rules in an open conflict are never averaged into a score; they are
// flagged for human adjudication instead. Callers must hold e.mu.
func (e *Engine) judgeLocked(s *model.Sample, rev model.Review) model.Judgment {
	j := model.Judgment{
		SampleID:    s.ID,
		RuleID:      rev.RuleID,
		RuleVersion: rev.RuleVersion,
		Level:       rev.Level,
		DecidedAt:   e.now(),
	}
	if e.conflictingRuleLocked(rev.RuleID) {
		j.Outcome = "needs-adjudication"
		return j
	}
	j.Score = rev.Score
	j.Outcome = "decided"
	return j
}

// Evaluate appends judgments for every review of one sample.
func (e *Engine) Evaluate(sampleID string) ([]model.Judgment, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.samples[sampleID]
	if !ok {
		return nil, ErrSampleNotFound
	}
	out := make([]model.Judgment, 0, len(s.Reviews))
	for _, rev := range s.Reviews {
		j := e.judgeLocked(s, rev)
		s.Judgments = append(s.Judgments, j)
		out = append(out, j)
	}
	return out, nil
}

// Adjudicate records a human decision for a conflict, persists it to a
// JSON batch, marks the conflict adjudicated, and appends manual
// judgments to every affected sample.
func (e *Engine) Adjudicate(conflictID, decidedBy string, level model.Level, note string) (model.Adjudication, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.conflicts[conflictID]
	if !ok {
		return model.Adjudication{}, ErrConflictNotFound
	}
	a := model.Adjudication{
		ConflictID: conflictID,
		FinalLevel: level,
		Note:       note,
		DecidedBy:  decidedBy,
		DecidedAt:  e.now(),
	}
	batch, err := e.store.SaveAdjudication(a)
	if err != nil {
		return model.Adjudication{}, err
	}
	a.Batch = batch
	c.Status = "adjudicated"
	for _, sid := range c.SampleIDs {
		s := e.samples[sid]
		for _, rv := range c.RuleVersions {
			s.Judgments = append(s.Judgments, model.Judgment{
				SampleID:    sid,
				RuleID:      rv.RuleID,
				RuleVersion: rv.Version,
				Level:       level,
				Outcome:     "decided",
				Manual:      true,
				DecidedAt:   e.now(),
			})
		}
	}
	return a, nil
}

// dependentSamplesLocked finds samples that depend on a rule: samples
// reviewed under the rule itself, plus samples reviewed under any rule
// that lists ruleID in DependsOn. Callers must hold e.mu.
func (e *Engine) dependentSamplesLocked(ruleID string) []string {
	dependents := map[string]bool{ruleID: true}
	for _, versions := range e.rules {
		latest := versions[len(versions)-1]
		for _, dep := range latest.DependsOn {
			if dep == ruleID {
				dependents[latest.ID] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, s := range e.samples {
		for _, rev := range s.Reviews {
			if dependents[rev.RuleID] {
				seen[s.ID] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Rerun re-evaluates only samples depending on the given rule, using the
// rule's latest version. Historical judgments are left untouched; new
// judgments are appended.
func (e *Engine) Rerun(ruleID string) ([]model.Judgment, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	versions, ok := e.rules[ruleID]
	if !ok {
		return nil, ErrRuleNotFound
	}
	latest := versions[len(versions)-1]
	out := []model.Judgment{}
	for _, sid := range e.dependentSamplesLocked(ruleID) {
		s := e.samples[sid]
		for _, rev := range s.Reviews {
			if rev.RuleID != ruleID {
				continue
			}
			rev.RuleVersion = latest.Version
			j := e.judgeLocked(s, rev)
			s.Judgments = append(s.Judgments, j)
			out = append(out, j)
		}
	}
	return out, nil
}

// SetClock overrides the time source, used by tests.
func (e *Engine) SetClock(now func() time.Time) { e.now = now }
