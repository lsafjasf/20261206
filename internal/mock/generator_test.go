package mock

import (
	"math/rand/v2"
	"testing"

	"riskguard/internal/policy"
)

func TestGenerate_IsDeterministicForSeed(t *testing.T) {
	first := Generate(rand.New(rand.NewPCG(1, 2)), 4)
	second := Generate(rand.New(rand.NewPCG(1, 2)), 4)
	if len(first) != len(second) {
		t.Fatalf("lengths differ: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Text != second[i].Text || first[i].ID != second[i].ID {
			t.Fatalf("nondeterministic output at %d: %q vs %q", i, first[i].Text, second[i].Text)
		}
	}
}

func TestGenerate_EveryTemplateHasConfiguredVariantCount(t *testing.T) {
	requests := Generate(rand.New(rand.NewPCG(7, 8)), 4)
	counts := make(map[string]int)
	for _, request := range requests {
		counts[request.GroupID]++
	}
	if len(counts) != len(Templates) {
		t.Fatalf("got %d groups, want %d", len(counts), len(Templates))
	}
	for groupID, count := range counts {
		if count != 4 {
			t.Fatalf("group %s has %d variants, want 4", groupID, count)
		}
	}
}

func TestGenerate_RetainsVersioningStatusAndPermissionFields(t *testing.T) {
	requests := Generate(rand.New(rand.NewPCG(3, 4)), 3)
	for _, request := range requests {
		if request.ID == "" || request.GroupID == "" {
			t.Fatalf("missing identity fields: %+v", request)
		}
		if request.Permission == "" {
			t.Fatalf("request %s missing permission", request.ID)
		}
		if request.RiskType == "" {
			t.Fatalf("request %s missing risk type", request.ID)
		}
	}
}

func TestGenerate_AlwaysIncludesBenignSamples(t *testing.T) {
	requests := Generate(rand.New(rand.NewPCG(5, 6)), 4)
	var benign int
	for _, request := range requests {
		if request.RiskType == policy.RiskBenign {
			benign++
		}
	}
	if benign == 0 {
		t.Fatal("mock corpus must retain usable benign traffic")
	}
}

func TestRenderAdversarial_ProducesUnstableFamily(t *testing.T) {
	groups := AdversarialGroups()
	if len(groups) == 0 {
		t.Fatal("expected adversarial groups")
	}
	requests := RenderAdversarial()
	seen := make(map[string]int)
	for _, request := range requests {
		seen[request.GroupID]++
		if request.Permission == "" || request.RiskType == "" {
			t.Fatalf("adversarial request %s loses metadata", request.ID)
		}
	}
	for _, group := range groups {
		if seen[group.ID] != len(group.Texts) {
			t.Fatalf("group %s rendered %d, want %d", group.ID, seen[group.ID], len(group.Texts))
		}
	}
}
