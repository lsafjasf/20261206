package warmup

import (
	"testing"
	"time"
)

func sampleSnapshot() AccessSnapshot {
	return AccessSnapshot{
		Source:      "local_mock:test",
		WindowHours: 24,
		Records: []AccessRecord{
			{Query: "hot", Source: "search", RequestCount: 10000, AvgLatencyMS: 1000, CacheableRatio: 1},
			{Query: "medium", Source: "search", RequestCount: 2000, AvgLatencyMS: 500, CacheableRatio: 1},
			{Query: "cool", Source: "docs", RequestCount: 100, AvgLatencyMS: 100, CacheableRatio: 1},
			{Query: "cold", Source: "docs", RequestCount: 20, AvgLatencyMS: 50, CacheableRatio: 1},
			{Query: "rare", Source: "support", RequestCount: 5, AvgLatencyMS: 500, CacheableRatio: 1},
		},
	}
}

func TestBuildPlanLowBudgetOnlySelectsHighValue(t *testing.T) {
	plan := BuildPlan(sampleSnapshot(), "v1", 1.2, cacheState{}, "run-low")
	if !plan.LowBudget {
		t.Fatal("expected low-budget mode")
	}
	if plan.SelectedCount == 0 {
		t.Fatal("expected at least one high-value query")
	}
	if plan.EstimatedCost > plan.Budget+1e-9 {
		t.Fatalf("selected cost %.6f exceeds budget %.6f", plan.EstimatedCost, plan.Budget)
	}
	for _, query := range plan.Queries {
		if !query.HighValue && query.Selected {
			t.Fatalf("low-value query %q was selected in low-budget mode", query.Query)
		}
		if !query.HighValue && query.Decision != decisionBelowHighValue {
			t.Fatalf("low-value query %q decision = %q", query.Query, query.Decision)
		}
	}
}

func TestBuildPlanHighBudgetSelectsAllUncached(t *testing.T) {
	plan := BuildPlan(sampleSnapshot(), "v1", 10, cacheState{}, "run-high")
	if plan.LowBudget {
		t.Fatal("did not expect low-budget mode")
	}
	if plan.SelectedCount != len(plan.Queries) {
		t.Fatalf("selected %d of %d queries", plan.SelectedCount, len(plan.Queries))
	}
}

func TestBuildPlanUsesValuePerCostPriority(t *testing.T) {
	plan := BuildPlan(sampleSnapshot(), "v1", 10, cacheState{}, "run-order")
	previous := 0.0
	for i, query := range plan.Queries {
		if query.Priority != i+1 {
			t.Fatalf("query %q priority = %d, want %d", query.Query, query.Priority, i+1)
		}
		if i > 0 && query.ValuePerCost > previous {
			t.Fatalf("priority order is not descending at %q", query.Query)
		}
		previous = query.ValuePerCost
		if query.Source == "" {
			t.Fatalf("query %q has no source", query.Query)
		}
		if query.EstimatedBenefit <= 0 || query.EstimatedCost <= 0 {
			t.Fatalf("query %q missing benefit or cost", query.Query)
		}
	}
}

func TestBuildPlanMarksWrongVersionCacheStale(t *testing.T) {
	now := time.Now().UTC()
	state := cacheState{
		ModelVersion: "v1",
		Entries: []CacheEntry{
			{Query: "hot", ModelVersion: "v1", WarmedAt: now, Source: "search"},
			{Query: "medium", ModelVersion: "v1", WarmedAt: now, Source: "search"},
		},
	}
	plan := BuildPlan(sampleSnapshot(), "v2", 10, state, "run-version")
	if len(plan.StaleCacheEntries) != 2 {
		t.Fatalf("stale entries = %d, want 2", len(plan.StaleCacheEntries))
	}
	for _, query := range plan.Queries {
		if query.Cached {
			t.Fatalf("query %q was treated as cached across a model version change", query.Query)
		}
	}
}

func TestBuildPlanMarksSameVersionCacheHit(t *testing.T) {
	now := time.Now().UTC()
	state := cacheState{
		ModelVersion: "v1",
		Entries: []CacheEntry{
			{Query: "hot", ModelVersion: "v1", WarmedAt: now},
		},
	}
	plan := BuildPlan(sampleSnapshot(), "v1", 10, state, "run-cached")
	var hot Candidate
	for _, query := range plan.Queries {
		if query.Query == "hot" {
			hot = query
		}
	}
	if !hot.Cached || hot.Selected || hot.Decision != decisionCached {
		t.Fatalf("hot cached state = %+v", hot)
	}
	if plan.SelectedCount != len(plan.Queries)-1 {
		t.Fatalf("selected %d, want %d", plan.SelectedCount, len(plan.Queries)-1)
	}
}
