// Package engine holds the rule registry, conflict detection, and
// sample re-evaluation logic.
package engine

import (
	"errors"
	"sort"
	"sync"
	"time"

	"reviewd/internal/model"
	"reviewd/internal/store"
)

// Engine keeps rules, samples, and conflicts in memory and persists
// adjudications and archived thresholds through a Store.
type Engine struct {
	mu        sync.RWMutex
	rules     map[string][]model.Rule // rule ID -> versions ascending
	samples   map[string]*model.Sample
	conflicts map[string]*model.Conflict
	store     *store.Store
	now       func() time.Time
}

// New creates an Engine persisting batches through st.
func New(st *store.Store) *Engine {
	return &Engine{
		rules:     map[string][]model.Rule{},
		samples:   map[string]*model.Sample{},
		conflicts: map[string]*model.Conflict{},
		store:     st,
		now:       time.Now,
	}
}

// ErrRuleNotFound is returned when a rule ID is unknown.
var ErrRuleNotFound = errors.New("rule not found")

// ErrSampleNotFound is returned when a sample ID is unknown.
var ErrSampleNotFound = errors.New("sample not found")

// ErrConflictNotFound is returned when a conflict ID is unknown.
var ErrConflictNotFound = errors.New("conflict not found")

// RegisterRule adds a new rule at version 1 and re-detects conflicts.
func (e *Engine) RegisterRule(r model.Rule) model.Rule {
	e.mu.Lock()
	defer e.mu.Unlock()
	r.Version = 1
	r.Status = "active"
	e.rules[r.ID] = []model.Rule{r}
	e.detectConflictsLocked()
	return r
}

// UpdateRule appends a new version of a rule. The previous threshold is
// archived to a JSON batch before the new version takes effect.
func (e *Engine) UpdateRule(id string, next model.Rule) (model.Rule, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	versions, ok := e.rules[id]
	if !ok {
		return model.Rule{}, ErrRuleNotFound
	}
	prev := versions[len(versions)-1]
	next.ID = id
	next.Version = prev.Version + 1
	next.Status = "active"
	if prev.Threshold != next.Threshold {
		_, err := e.store.SaveThreshold(model.ThresholdRecord{
			RuleID:       id,
			Version:      prev.Version,
			OldThreshold: prev.Threshold,
			NewThreshold: next.Threshold,
			ArchivedAt:   e.now(),
		})
		if err != nil {
			return model.Rule{}, err
		}
	}
	e.rules[id] = append(versions, next)
	e.detectConflictsLocked()
	return next, nil
}

// Rules returns every registered rule version, sorted by ID and version.
func (e *Engine) Rules() []model.Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.Rule, 0)
	for _, versions := range e.rules {
		out = append(out, versions...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Version < out[j].Version
	})
	return out
}

// AddSample registers a sample together with its reviews.
func (e *Engine) AddSample(s model.Sample) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples[s.ID] = &s
	e.detectConflictsLocked()
}

// Sample returns a copy of one sample.
func (e *Engine) Sample(id string) (model.Sample, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	s, ok := e.samples[id]
	if !ok {
		return model.Sample{}, ErrSampleNotFound
	}
	return *s, nil
}

// Samples returns all samples sorted by ID.
func (e *Engine) Samples() []model.Sample {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.Sample, 0, len(e.samples))
	for _, s := range e.samples {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
