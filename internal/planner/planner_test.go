package planner

import (
	"strings"
	"testing"

	"toolplan/internal/domain"
)

func TestPlanComparesRiskAndSelectsSafestCandidate(t *testing.T) {
	budget := 2.0
	result := Plan(Input{
		Request: domain.PlanRequest{
			Goal:       "look up a document without mutating the index",
			Capability: "docs.lookup",
			Budget:     &budget,
		},
		Actor:       "alice",
		Permissions: []string{"docs:read"},
		Tools:       fixtureTools(),
	})

	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(result.Candidates))
	}
	if len(result.Comparisons) != 1 {
		t.Fatalf("comparisons = %d, want 1", len(result.Comparisons))
	}
	if result.Decision.SelectedToolID != "docs.search" {
		t.Fatalf("selected tool = %q, want docs.search", result.Decision.SelectedToolID)
	}
	if result.Decision.SelectedToolVersion != "1.4.2" {
		t.Fatalf("selected version = %q, want 1.4.2", result.Decision.SelectedToolVersion)
	}
	if len(result.Decision.Rationale) == 0 {
		t.Fatal("selection rationale is empty")
	}
	if !strings.Contains(result.Decision.Rationale, "docs.reindex 2.1.0 was excluded") {
		t.Fatalf("rationale does not explain the stronger tool exclusion: %s", result.Decision.Rationale)
	}

	search := findCandidate(t, result.Candidates, "docs.search")
	if !search.Selected || !search.Eligible {
		t.Fatalf("search candidate must be selected and eligible: %+v", search)
	}
	if search.Irreversible || search.SideEffectScope != "read_only" {
		t.Fatalf("search has unexpected side effects: %+v", search)
	}

	reindex := findCandidate(t, result.Candidates, "docs.reindex")
	if reindex.Selected || reindex.Eligible {
		t.Fatalf("reindex candidate must be excluded: %+v", reindex)
	}
	if !strings.Contains(strings.Join(reindex.MissingPermissions, ","), "index:admin") {
		t.Fatalf("reindex missing permissions = %v", reindex.MissingPermissions)
	}

	comparison := result.Comparisons[0]
	if len(comparison.OverlappingCapabilities) != 1 || comparison.OverlappingCapabilities[0] != "docs.lookup" {
		t.Fatalf("overlap = %v", comparison.OverlappingCapabilities)
	}
	permissionsDiff := findDifference(t, comparison.Differences, "permissions")
	if permissionsDiff.Changed != true || permissionsDiff.OnlyInA == nil {
		t.Fatalf("permission difference not reproduced: %+v", permissionsDiff)
	}
	costDiff := findDifference(t, comparison.Differences, "estimated_cost")
	aCost, okA := costDiff.A.(float64)
	bCost, okB := costDiff.B.(float64)
	if !okA || !okB || aCost != 3.8 || bCost != 0.35 || !costDiff.Changed {
		t.Fatalf("cost difference = %+v", costDiff)
	}
	irreversibleDiff := findDifference(t, comparison.Differences, "irreversible")
	if !irreversibleDiff.Changed || irreversibleDiff.A != true || irreversibleDiff.B != false {
		t.Fatalf("irreversible difference = %+v", irreversibleDiff)
	}
}

func TestPlanHonorsEligiblePreferredIrreversibleTool(t *testing.T) {
	result := Plan(Input{
		Request: domain.PlanRequest{
			Goal:          "rebuild the index",
			Capability:    "docs.lookup",
			PreferredTool: "docs.reindex",
		},
		Actor:       "bob",
		Permissions: []string{"docs:read", "docs:write", "index:admin"},
		Tools:       fixtureTools(),
	})

	if result.Decision.SelectedToolID != "docs.reindex" {
		t.Fatalf("selected tool = %q, want docs.reindex", result.Decision.SelectedToolID)
	}
	if !strings.Contains(result.Decision.Rationale, "explicitly requested") {
		t.Fatalf("rationale = %s", result.Decision.Rationale)
	}
	if len(result.Decision.ApprovalReasons) < 2 {
		t.Fatalf("irreversible approval reasons = %v", result.Decision.ApprovalReasons)
	}
}

func TestPlanReturnsCandidatesButNoSelectionWhenAllIneligible(t *testing.T) {
	budget := 0.1
	result := Plan(Input{
		Request: domain.PlanRequest{
			Goal:       "look up a document",
			Capability: "docs.lookup",
			Budget:     &budget,
		},
		Actor:       "alice",
		Permissions: []string{"docs:read"},
		Tools:       fixtureTools(),
	})
	if result.Decision.SelectedToolID != "" {
		t.Fatalf("selected tool = %q, want empty", result.Decision.SelectedToolID)
	}
	if result.Decision.RequiresApproval {
		t.Fatal("no candidate should not request approval")
	}
	if !strings.Contains(result.Decision.Rationale, "No candidate is currently eligible") {
		t.Fatalf("rationale = %s", result.Decision.Rationale)
	}
	for _, candidate := range result.Candidates {
		if candidate.Eligible {
			t.Fatalf("candidate unexpectedly eligible: %+v", candidate)
		}
	}
}

func TestValidateRequest(t *testing.T) {
	negative := -1.0
	for _, request := range []domain.PlanRequest{
		{Capability: "docs.lookup"},
		{Goal: "goal"},
		{Goal: "goal", Capability: "docs.lookup", Budget: &negative},
	} {
		if err := ValidateRequest(request); err == nil {
			t.Fatalf("request %+v unexpectedly valid", request)
		}
	}
}

func fixtureTools() []domain.Tool {
	return []domain.Tool{
		{
			ID:            "docs.search",
			Version:       "1.4.2",
			Capabilities:  []string{"docs.lookup"},
			Permissions:   []string{"docs:read"},
			EstimatedCost: 0.35,
			Mode:          domain.ModeNormal,
			SideEffect: domain.SideEffect{
				Scope:        "read_only",
				Targets:      []string{"documents"},
				Irreversible: false,
			},
		},
		{
			ID:            "docs.reindex",
			Version:       "2.1.0",
			Capabilities:  []string{"docs.lookup"},
			Permissions:   []string{"docs:read", "docs:write", "index:admin"},
			EstimatedCost: 3.8,
			Mode:          domain.ModeNormal,
			SideEffect: domain.SideEffect{
				Scope:        "index_mutation",
				Targets:      []string{"documents", "search-index"},
				Irreversible: true,
			},
		},
	}
}

func findCandidate(t *testing.T, candidates []domain.Candidate, id string) domain.Candidate {
	t.Helper()
	for _, candidate := range candidates {
		if candidate.ToolID == id {
			return candidate
		}
	}
	t.Fatalf("candidate %s not found", id)
	return domain.Candidate{}
}

func findDifference(t *testing.T, differences []domain.Difference, field string) domain.Difference {
	t.Helper()
	for _, difference := range differences {
		if difference.Field == field {
			return difference
		}
	}
	t.Fatalf("difference %s not found", field)
	return domain.Difference{}
}
