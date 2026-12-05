// Package mock generates local fixture data: divergent reviews, missing
// references, and resource leases in assorted states.
package mock

import (
	"fmt"
	"time"

	"reviewd/internal/engine"
	"reviewd/internal/lease"
	"reviewd/internal/model"
)

// Report summarizes what a mock run produced and verified.
type Report struct {
	RulesRegistered   int            `json:"rulesRegistered"`
	SamplesAdded      int            `json:"samplesAdded"`
	DivergentSamples  []string       `json:"divergentSamples"`
	MissingReferences []string       `json:"missingReferences"`
	LeaseStatus       map[string]int `json:"leaseStatus"`
	Conflicts         []string       `json:"conflicts"`
}

// Run seeds the engine with conflicting rules and samples carrying
// divergent reviews and missing references, then reconciles leases and
// cross-checks their status.
func Run(e *engine.Engine, lm *lease.Manager) Report {
	now := time.Now()
	lm.SetClock(func() time.Time { return now })

	e.RegisterRule(model.Rule{ID: "rule-clarity", Fragment: "intro", Level: model.LevelMedium, Threshold: 0.5})
	e.RegisterRule(model.Rule{ID: "rule-tone", Fragment: "intro", Level: model.LevelHigh, Threshold: 0.7})
	e.RegisterRule(model.Rule{ID: "rule-citation", Fragment: "body", Level: model.LevelLow, Threshold: 0.3})

	divergent := model.Sample{
		ID:      "sample-divergent",
		Content: "intro body conclusion",
		Reviews: []model.Review{
			{Reviewer: "alice", RuleID: "rule-clarity", RuleVersion: 1, Level: model.LevelLow, Score: 0.2, Reference: "doc#1"},
			{Reviewer: "bob", RuleID: "rule-tone", RuleVersion: 1, Level: model.LevelCritical, Score: 0.95, Reference: "doc#2"},
		},
	}
	missing := model.Sample{
		ID:      "sample-missing-ref",
		Content: "intro body",
		Reviews: []model.Review{
			{Reviewer: "carol", RuleID: "rule-clarity", RuleVersion: 1, Level: model.LevelMedium, Score: 0.6},
			{Reviewer: "dan", RuleID: "rule-citation", RuleVersion: 1, Level: model.LevelLow, Score: 0.1},
		},
	}
	e.AddSample(divergent)
	e.AddSample(missing)

	lm.Acquire("lease-1", "gpu-0", "worker-a", time.Hour)
	lm.Acquire("lease-2", "gpu-1", "worker-b", -time.Minute) // already expired
	lm.Acquire("lease-3", "disk-0", "worker-a", time.Hour)
	_ = lm.Release("lease-3")

	report := Report{
		RulesRegistered:  3,
		SamplesAdded:     2,
		DivergentSamples: []string{divergent.ID},
		LeaseStatus:      map[string]int{},
	}
	for _, rev := range missing.Reviews {
		if rev.Reference == "" {
			report.MissingReferences = append(report.MissingReferences, fmt.Sprintf("%s/%s", missing.ID, rev.RuleID))
		}
	}
	for _, l := range lm.Reconcile() {
		report.LeaseStatus[l.Status]++
	}
	for _, c := range e.Conflicts("", 0) {
		report.Conflicts = append(report.Conflicts, c.ID)
	}
	return report
}
