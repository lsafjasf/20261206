package rewrite_test

import (
	"strings"
	"testing"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/mock"
	"rewriteguard/internal/rewrite"
)

func snapshotFrom(t *testing.T, mockID string) (domain.QuerySnapshot, mock.AmbiguousQuery) {
	t.Helper()
	q, err := mock.NewProvider().Query(mockID)
	if err != nil {
		t.Fatalf("mock query %s: %v", mockID, err)
	}
	original := q.Original()
	return domain.QuerySnapshot{
		ID:        "snap-test",
		Digest:    domain.ComputeSnapshotDigest(original),
		Original:  original,
		CreatedAt: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
	}, q
}

func TestScopeWidenPreservesFiltersAndNegation(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-neg-nuts")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	if result.Status != domain.SnapshotStopped {
		t.Fatalf("negation-relax candidate must stop the pipeline, got %s", result.Status)
	}
	valid := 0
	for _, rw := range variants {
		if rw.Status == domain.StatusValid {
			valid++
			if !domain.HasNegationConstraint(rw.Constraints, "坚果", "不含") {
				t.Fatalf("valid rewrite %s lost negation constraint", rw.ID)
			}
		}
	}
	if valid != 2 {
		t.Fatalf("expected 2 valid variants, got %d", valid)
	}
	for _, rw := range variants {
		if rw.Strategy == rewrite.StrategyScopeWiden {
			if !rw.ScopeBroadened {
				t.Fatalf("scope variant not marked broadened")
			}
			values := categoryValues(rw.Constraints)
			if !values["snack"] || !values["food"] {
				t.Fatalf("scope variant constraints = %+v", rw.Constraints)
			}
		}
	}
}

func TestNegationLossInvalidatesAndStops(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-neg-laptop")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	if !result.Validation.Validated {
		t.Fatalf("expected structurally valid snapshot: %+v", result.Validation.Errors)
	}
	if result.Status != domain.SnapshotStopped {
		t.Fatalf("status = %s, want stopped", result.Status)
	}
	var inv *domain.Invalidation
	for i := range variants {
		if variants[i].Strategy == rewrite.StrategyNegationRelax {
			inv = variants[i].Invalidation
		}
	}
	if inv == nil || inv.Code != domain.CodeNegationLost {
		t.Fatalf("missing negation_lost invalidation: %+v", inv)
	}
	if len(inv.MissingTokens) == 0 || inv.MissingTokens[0] != "without" {
		t.Fatalf("missing token not recorded: %+v", inv)
	}
	if len(inv.MissingTargets) == 0 || inv.MissingTargets[0] != "numeric keypad" {
		t.Fatalf("missing target not recorded: %+v", inv)
	}
	if !hasCheck(result.Validation.Checks, "execution_stopped_before_recall") {
		t.Fatalf("stop check missing: %v", result.Validation.Checks)
	}
}

func TestRewritingMarkersButDroppingFilterIsStillThisNegationLoss(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-neg-nuts")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	// Keep the text but remove the explicit not_contains constraint.
	for i := range variants {
		if variants[i].Strategy != rewrite.StrategySynonymExpand {
			continue
		}
		kept := variants[i].Constraints[:0]
		for _, c := range variants[i].Constraints {
			if c.Negation {
				continue
			}
			kept = append(kept, c)
		}
		variants[i].Constraints = kept
	}
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	if result.Status != domain.SnapshotStopped {
		t.Fatalf("constraint-only negation loss did not stop pipeline")
	}
	for _, rw := range variants {
		if rw.Strategy == rewrite.StrategySynonymExpand && rw.Status != domain.StatusInvalid {
			t.Fatalf("rewrite with dropped negation filter stayed valid")
		}
	}
}

func TestChangingNegationTargetInvalidatesRewrite(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-neg-nuts")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	for i := range variants {
		if variants[i].Strategy != rewrite.StrategySynonymExpand {
			continue
		}
		// Keep the marker word "不含" but change the excluded target. The
		// original negation condition is no longer the same condition.
		variants[i].Text = strings.ReplaceAll(variants[i].Text, "坚果", "花生")
	}
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	var targetReason string
	for _, rw := range variants {
		if rw.Strategy == rewrite.StrategySynonymExpand && rw.Invalidation != nil {
			targetReason = rw.Invalidation.Reason
		}
	}
	if result.Status != domain.SnapshotStopped || targetReason == "" {
		t.Fatalf("negation target change was not rejected: %+v", result)
	}
}

func TestRewriteMustShareSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-scope-phone")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	variants[0].SnapshotDigest = strings.Repeat("0", 64)
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	if result.Validation.Validated || result.Status != domain.SnapshotStopped {
		t.Fatalf("mismatched snapshot accepted: %+v", result)
	}
}

func TestNoNegationSnapshotIsReady(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot, q := snapshotFrom(t, "amb-scope-phone")
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	if result.Status != domain.SnapshotReady {
		t.Fatalf("status = %s, want ready", result.Status)
	}
	for _, rw := range variants {
		if rw.Status != domain.StatusValid {
			t.Fatalf("unexpected invalid rewrite: %+v", rw)
		}
	}
}

func categoryValues(constraints []domain.Constraint) map[string]bool {
	out := map[string]bool{}
	for _, c := range constraints {
		if c.Field != "category" {
			continue
		}
		for _, v := range c.Values {
			out[v] = true
		}
	}
	return out
}

func hasCheck(checks []string, want string) bool {
	for _, check := range checks {
		if check == want {
			return true
		}
	}
	return false
}
