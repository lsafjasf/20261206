package mock_test

import (
	"path/filepath"
	"testing"

	"regionpolicy/internal/mock"
)

func TestLoadSeedPolicy(t *testing.T) {
	policyPath := filepath.Join("..", "..", "mockdata", "policies.json")
	policy, err := mock.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy() error = %v", err)
	}
	if policy.ID != "housing-fund-base" {
		t.Fatalf("policy ID = %q", policy.ID)
	}
	if len(policy.Regions) != 4 {
		t.Fatalf("regions = %d, want 4", len(policy.Regions))
	}
	if len(policy.Versions) != 10 {
		t.Fatalf("versions = %d, want 10", len(policy.Versions))
	}
	want := map[string]bool{
		"sh-hpf-2024": true, "sh-hpf-2025": true, "sh-hpf-2026": true,
		"bj-hpf-2024": true, "bj-hpf-2025": true, "bj-hpf-2026": true,
		"sz-hpf-2024": true, "sz-hpf-2025": true,
		"gz-hpf-2026-a": true, "gz-hpf-2026-b": true,
	}
	for _, version := range policy.Versions {
		if !want[version.ID] {
			t.Errorf("unexpected seed version %q", version.ID)
		}
		if len(version.Clauses) == 0 {
			t.Errorf("version %s has no clauses", version.ID)
		}
	}
}

func TestLoadRejectsMissingReplacementTarget(t *testing.T) {
	policyPath := filepath.Join("..", "..", "mockdata", "policies.json")
	policy, err := mock.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := range policy.Versions {
		if policy.Versions[i].ID == "sz-hpf-2025" {
			policy.Versions[i].SupersededBy = "missing-version"
		}
	}
	if err := mock.Validate(policy); err == nil {
		t.Fatal("Validate() expected missing replacement error")
	}
}
