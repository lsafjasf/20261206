package main

import (
	"fmt"
	"time"
)

type LeaseProbe struct {
	Resource          string `json:"resource"`
	FirstLeaseID      string `json:"firstLeaseId"`
	ConflictingHolder string `json:"conflictingHolder"`
	ConflictRejected  bool   `json:"conflictRejected"`
}

type PipelineResult struct {
	Pairs       []Pair
	Reasons     []PreferenceReason
	Consistency []ConsistencyRecord
	Reviews     []ManualReview
	Leases      []Lease
	Probe       LeaseProbe
	Dedup       map[string]int
}

func runPipeline(store *Store) (*PipelineResult, error) {
	models := seedModels()
	identities := seedIdentities()
	sources := seedSources()
	pairs := seedPairs()
	judges := judgesByID()
	lm := NewLeaseManager(time.Now)

	var reasons []PreferenceReason
	var consistency []ConsistencyRecord
	var reviews []ManualReview
	for _, p := range pairs {
		j, ok := judges[p.JudgeID]
		if !ok {
			return nil, fmt.Errorf("unknown judge %q", p.JudgeID)
		}
		evals, err := evaluatePair(p, j, lm)
		if err != nil {
			return nil, err
		}
		for _, ev := range evals {
			reasons = append(reasons, reasonFromEval(p, ev))
		}
		rec := reconcile(p, evals[0], evals[1])
		consistency = append(consistency, rec)
		reviews = append(reviews, buildReviews(p, rec)...)
	}

	probeLease, err := lm.Acquire("probe:lease-conflict", "probe-worker", 30*time.Minute)
	if err != nil {
		return nil, err
	}
	probe := LeaseProbe{
		Resource:          probeLease.Resource,
		FirstLeaseID:      probeLease.ID,
		ConflictingHolder: "intruder-worker",
	}
	if _, err := lm.Acquire("probe:lease-conflict", "intruder-worker", 30*time.Minute); err != nil {
		probe.ConflictRejected = true
	}

	dupSources := append(append([]Source{}, sources...), sources...)
	dupPairs := append(append([]Pair{}, pairs...), pairs...)
	dupReasons := append(append([]PreferenceReason{}, reasons...), reasons...)
	dupConsistency := append(append([]ConsistencyRecord{}, consistency...), consistency...)
	dupReviews := append(append([]ManualReview{}, reviews...), reviews...)

	uniqueSources, dropSources := dedupBy(dupSources, func(s Source) string { return s.ID })
	uniquePairs, dropPairs := dedupBy(dupPairs, func(p Pair) string { return p.ID })
	uniqueReasons, dropReasons := dedupBy(dupReasons, func(r PreferenceReason) string { return r.ID })
	uniqueConsistency, dropConsistency := dedupBy(dupConsistency, func(c ConsistencyRecord) string { return c.PairID })
	uniqueReviews, dropReviews := dedupBy(dupReviews, func(r ManualReview) string { return r.ID })
	uniqueLeases, dropLeases := dedupBy(lm.List(), func(l Lease) string { return l.ID })

	collections := map[string]any{
		"models":             models,
		"identity-sealed":    identities,
		"sources":            uniqueSources,
		"pairs":              uniquePairs,
		"preference-reasons": uniqueReasons,
		"consistency":        uniqueConsistency,
		"manual-reviews":     uniqueReviews,
		"leases":             uniqueLeases,
	}
	for name, v := range collections {
		if err := store.Save(name, v); err != nil {
			return nil, err
		}
	}

	return &PipelineResult{
		Pairs:       uniquePairs,
		Reasons:     uniqueReasons,
		Consistency: uniqueConsistency,
		Reviews:     uniqueReviews,
		Leases:      uniqueLeases,
		Probe:       probe,
		Dedup: map[string]int{
			"sources":           dropSources,
			"pairRecords":       dropPairs,
			"preferenceReasons": dropReasons,
			"consistency":       dropConsistency,
			"manualReviews":     dropReviews,
			"leases":            dropLeases,
		},
	}, nil
}
