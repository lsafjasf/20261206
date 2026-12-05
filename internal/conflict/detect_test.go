package conflict_test

import (
	"path/filepath"
	"testing"
	"time"

	"regionpolicy/internal/conflict"
	"regionpolicy/internal/domain"
	"regionpolicy/internal/mock"
)

func TestDetectGuangzhouOverlapAndValueMismatches(t *testing.T) {
	policy, err := mock.LoadPolicy(filepath.Join("..", "..", "mockdata", "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	items := conflict.Detect(policy, at)
	if len(items) != 3 {
		t.Fatalf("conflicts = %d, want 3: %+v", len(items), items)
	}
	byID := make(map[string]domain.Conflict, len(items))
	for _, item := range items {
		byID[item.ID] = item
		if item.Region != "CN-GZ" {
			t.Errorf("conflict %s region = %q", item.ID, item.Region)
		}
		if len(item.Sources) != 2 {
			t.Errorf("conflict %s sources = %d, want 2", item.ID, len(item.Sources))
		}
		if item.Status != "open" {
			t.Errorf("conflict %s status = %q", item.ID, item.Status)
		}
	}
	overlapID := "CF-housing-fund-base-OVERLAP-gz-hpf-2026-a__gz-hpf-2026-b"
	if _, ok := byID[overlapID]; !ok {
		t.Errorf("missing overlap conflict %s; ids=%v", overlapID, mapKeys(byID))
	}
	lowerID := "CF-housing-fund-base-MISMATCH-base.lower__gz-hpf-2026-a__gz-hpf-2026-b"
	lower, ok := byID[lowerID]
	if !ok {
		t.Fatalf("missing lower mismatch %s; ids=%v", lowerID, mapKeys(byID))
	}
	if lower.Type != "clause_value_mismatch" || len(lower.EvidenceIDs) != 2 {
		t.Fatalf("unexpected lower conflict: %+v", lower)
	}
	if lower.Details[0].LeftValue != "2300元/月" || lower.Details[0].RightValue != "2500元/月" {
		t.Fatalf("unexpected values: %+v", lower.Details[0])
	}
	upperID := "CF-housing-fund-base-MISMATCH-base.upper__gz-hpf-2026-a__gz-hpf-2026-b"
	if _, ok := byID[upperID]; !ok {
		t.Errorf("missing upper mismatch %s", upperID)
	}
}

func TestLinkedVersionsDoNotCreateOverlapConflict(t *testing.T) {
	policy, err := mock.LoadPolicy(filepath.Join("..", "..", "mockdata", "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	items := conflict.Detect(policy, time.Now())
	for _, item := range items {
		if item.Region == "CN-SH" || item.Region == "CN-BJ" || item.Region == "CN-SZ" {
			t.Fatalf("linked chain produced conflict in %s: %s", item.Region, item.ID)
		}
	}
}

func mapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}
