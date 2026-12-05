package warmup

import (
	"math"
	"sort"
)

const (
	decisionSelected        = "selected"
	decisionCached          = "cached"
	decisionBudgetExhausted = "budget_exhausted"
	decisionBelowHighValue  = "below_high_value"
	budgetUnit              = "estimated_compute_seconds"
)

// BuildPlan scores the mock access records and allocates a fixed budget.
// Benefit is seconds of request latency avoided per observed hour. Cost is a
// normalized warm-up compute estimate derived from latency.
func BuildPlan(snapshot AccessSnapshot, modelVersion string, budget float64, state cacheState, runID string) WarmupPlan {
	candidates := scoreCandidates(snapshot, modelVersion, state)
	plan := WarmupPlan{
		RunID:             runID,
		ModelVersion:      modelVersion,
		Source:            snapshot.Source,
		Budget:            budget,
		BudgetUnit:        budgetUnit,
		StaleCacheEntries: staleEntries(state, modelVersion),
		CandidateCount:    len(candidates),
		Queries:           candidates,
	}

	uncachedCost := 0.0
	for _, candidate := range candidates {
		if !candidate.Cached {
			uncachedCost += candidate.EstimatedCost
		}
	}
	plan.LowBudget = budget < uncachedCost-1e-9
	plan.HighValueThreshold = highValueThreshold(candidates)
	for i := range plan.Queries {
		plan.Queries[i].HighValue = plan.Queries[i].ValuePerCost >= plan.HighValueThreshold
	}

	remaining := math.Max(0, budget)
	for _, candidate := range plan.Queries {
		index := candidate.Priority - 1
		switch {
		case candidate.Cached:
			plan.Queries[index].Decision = decisionCached
		case plan.LowBudget && !candidate.HighValue:
			plan.Queries[index].Decision = decisionBelowHighValue
		case candidate.EstimatedCost <= remaining+1e-9:
			plan.Queries[index].Selected = true
			plan.Queries[index].Decision = decisionSelected
			remaining -= candidate.EstimatedCost
		default:
			plan.Queries[index].Decision = decisionBudgetExhausted
		}
	}
	for i := range plan.Queries {
		if plan.Queries[i].Selected {
			plan.SelectedCount++
			plan.EstimatedBenefit += plan.Queries[i].EstimatedBenefit
			plan.EstimatedCost += plan.Queries[i].EstimatedCost
		}
	}
	plan.EstimatedBenefit = round(plan.EstimatedBenefit, 6)
	plan.EstimatedCost = round(plan.EstimatedCost, 6)
	plan.RemainingBudget = round(math.Max(0, remaining), 6)
	plan.HighValueThreshold = round(plan.HighValueThreshold, 6)
	return plan
}

func scoreCandidates(snapshot AccessSnapshot, modelVersion string, state cacheState) []Candidate {
	cached := validCacheEntries(state, modelVersion)
	windowHours := snapshot.WindowHours
	if windowHours <= 0 {
		windowHours = 24
	}
	candidates := make([]Candidate, 0, len(snapshot.Records))
	for _, record := range snapshot.Records {
		requestsPerHour := float64(record.RequestCount) / windowHours
		benefit := requestsPerHour * record.CacheableRatio * record.AvgLatencyMS / 1000
		cost := 0.1 + record.AvgLatencyMS/1000
		value := 0.0
		if cost > 0 {
			value = benefit / cost
		}
		_, isCached := cached[record.Query]
		candidates = append(candidates, Candidate{
			Query:            record.Query,
			Source:           record.Source,
			ModelVersion:     modelVersion,
			RequestCount:     record.RequestCount,
			RequestsPerHour:  round(requestsPerHour, 6),
			AvgLatencyMS:     round(record.AvgLatencyMS, 6),
			CacheableRatio:   round(record.CacheableRatio, 6),
			EstimatedBenefit: round(benefit, 6),
			EstimatedCost:    round(cost, 6),
			ValuePerCost:     round(value, 6),
			Selected:         false,
			Cached:           isCached,
			Decision:         decisionBudgetExhausted,
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].ValuePerCost != candidates[j].ValuePerCost {
			return candidates[i].ValuePerCost > candidates[j].ValuePerCost
		}
		if candidates[i].RequestCount != candidates[j].RequestCount {
			return candidates[i].RequestCount > candidates[j].RequestCount
		}
		return candidates[i].Query < candidates[j].Query
	})
	for i := range candidates {
		candidates[i].Priority = i + 1
	}
	return candidates
}

func highValueThreshold(candidates []Candidate) float64 {
	if len(candidates) == 0 {
		return 0
	}
	values := make([]float64, 0, len(candidates))
	for _, candidate := range candidates {
		values = append(values, candidate.ValuePerCost)
	}
	sort.Float64s(values)
	index := int(math.Ceil(float64(len(values))*0.75)) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index]
}

func validCacheEntries(state cacheState, modelVersion string) map[string]CacheEntry {
	entries := make(map[string]CacheEntry)
	if state.ModelVersion != modelVersion {
		return entries
	}
	for _, entry := range state.Entries {
		if entry.ModelVersion == modelVersion {
			entries[entry.Query] = entry
		}
	}
	return entries
}

func staleEntries(state cacheState, modelVersion string) []CacheEntry {
	stale := make([]CacheEntry, 0)
	for _, entry := range state.Entries {
		if entry.ModelVersion != modelVersion {
			stale = append(stale, entry)
		}
	}
	sort.Slice(stale, func(i, j int) bool {
		if stale[i].Query != stale[j].Query {
			return stale[i].Query < stale[j].Query
		}
		return stale[i].ModelVersion < stale[j].ModelVersion
	})
	return stale
}

func round(value float64, places int) float64 {
	factor := math.Pow(10, float64(places))
	return math.Round(value*factor) / factor
}
