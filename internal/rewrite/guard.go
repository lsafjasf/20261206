package rewrite

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"rewriteguard/internal/domain"
)

// Guard validates generated rewrites before recall or archive.
type Guard struct{}

// NewGuard returns a stateless rewrite guard.
func NewGuard() *Guard { return &Guard{} }

// Result contains the status the snapshot should take after validation.
type Result struct {
	Validation domain.Validation
	Status     string
}

// Validate enforces the shared-snapshot contract, per-rewrite constraints and
// the negation stop rule. Invalid rewrites stay in the slice with their
// invalidation reason attached; they are never removed or merged away.
func (g *Guard) Validate(snapshot domain.QuerySnapshot, variants []domain.RewriteVariant, now time.Time) Result {
	checks := []string{"original_question_preserved"}
	var errs []string
	if snapshot.Original.Text == "" || snapshot.Digest == "" {
		errs = append(errs, "snapshot has no original question or digest")
	}
	if want := domain.ComputeSnapshotDigest(snapshot.Original); snapshot.Digest != want {
		errs = append(errs, "snapshot digest does not match the original question")
	}
	checks = append(checks, "snapshot_shared_by_original_and_rewrites")

	versions := make(map[int]string)
	for i := range variants {
		rw := &variants[i]
		rw.Status = domain.StatusValid
		rw.Invalidation = nil
		if rw.SnapshotID != snapshot.ID || rw.SnapshotDigest != snapshot.Digest {
			errs = append(errs, fmt.Sprintf("rewrite %q does not reference the shared snapshot", rw.ID))
			rw.Status = domain.StatusInvalid
			continue
		}
		if rw.Version <= 0 {
			errs = append(errs, fmt.Sprintf("rewrite %q has invalid version %d", rw.ID, rw.Version))
		} else if other, ok := versions[rw.Version]; ok {
			errs = append(errs, fmt.Sprintf("rewrite versions are not unique: %s and %s both use %d", other, rw.ID, rw.Version))
		} else {
			versions[rw.Version] = rw.ID
		}
	}
	if len(errs) == 0 {
		checks = append(checks, "rewrite_versions_unique")
	}

	stopped := false
	for i := range variants {
		rw := &variants[i]
		if rw.Status == domain.StatusInvalid && rw.Invalidation == nil {
			// Structural problem already recorded; do not pretend recall is safe.
			stopped = true
			continue
		}
		invalidated := validateConstraints(snapshot, rw, now)
		if invalidated {
			stopped = true
			checks = append(checks, "constraints_explicit:"+rw.ID+"=invalid")
		} else {
			checks = append(checks, "constraints_explicit:"+rw.ID+"=preserved")
		}

		guardState := validateNegations(snapshot, rw, now)
		checks = append(checks, "negation_guard:"+rw.ID+"="+guardState)
		if guardState == "lost" {
			stopped = true
		}
	}
	if stopped {
		checks = append(checks, "execution_stopped_before_recall")
	}

	valid := len(errs) == 0
	if stopped && valid {
		return Result{
			Validation: domain.Validation{Validated: true, Checks: checks},
			Status:     domain.SnapshotStopped,
		}
	}
	if !valid {
		return Result{
			Validation: domain.Validation{Validated: false, Checks: checks, Errors: errs},
			Status:     domain.SnapshotStopped,
		}
	}
	return Result{
		Validation: domain.Validation{Validated: true, Checks: checks},
		Status:     domain.SnapshotReady,
	}
}

func validateConstraints(snapshot domain.QuerySnapshot, rw *domain.RewriteVariant, now time.Time) bool {
	if len(rw.Constraints) == 0 {
		invalidate(rw, domain.CodeConstraintMissing, now, nil, nil,
			fmt.Sprintf("rewrite %q has no explicit filter constraints", rw.ID))
		return true
	}
	var missing []string
	for _, original := range snapshot.Original.Constraints {
		if original.Negation || original.Operator == "not_contains" {
			continue
		}
		present, extra := matchConstraint(original, rw.Constraints)
		if !present {
			missing = append(missing, original.Field+"="+strings.Join(original.Values, ","))
			continue
		}
		if extra && !rw.ScopeBroadened {
			invalidate(rw, domain.CodeScopeChangeUnexplained, now, nil, nil,
				fmt.Sprintf("rewrite %q expands %s but scope_broadened is false", rw.ID, original.Field))
			return true
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		invalidate(rw, domain.CodeConstraintMissing, now, nil, nil,
			fmt.Sprintf("rewrite %q dropped original filter constraint(s): %s", rw.ID, strings.Join(missing, "; ")))
		return true
	}
	if rw.ScopeBroadened && !hasExtraValues(snapshot.Original.Constraints, rw.Constraints) {
		invalidate(rw, domain.CodeScopeChangeUnexplained, now, nil, nil,
			fmt.Sprintf("rewrite %q claims scope_broadened but no filter value was added", rw.ID))
		return true
	}
	return false
}

func validateNegations(snapshot domain.QuerySnapshot, rw *domain.RewriteVariant, now time.Time) string {
	if len(snapshot.Original.Negations) == 0 {
		return "not_applicable"
	}
	var missingTokens, missingTargets []string
	for _, neg := range snapshot.Original.Negations {
		tokenOK := domain.ContainsFold(rw.Text, neg.Token)
		targetOK := domain.ContainsFold(rw.Text, neg.Target)
		// The text and the explicit filter must agree. Either one missing is a
		// lost negation, not a harmless wording change.
		keepOK := domain.HasNegationConstraint(rw.Constraints, neg.Target, neg.Token)
		if !tokenOK {
			missingTokens = append(missingTokens, neg.Token)
		}
		if !targetOK || !keepOK {
			missingTargets = append(missingTargets, neg.Target)
		}
	}
	if len(missingTokens) == 0 && len(missingTargets) == 0 {
		if rw.Status != domain.StatusInvalid {
			rw.Status = domain.StatusValid
		}
		rw.NegationChanged = false
		rw.PreservedNegations = negationTokens(snapshot.Original.Negations)
		return "preserved"
	}
	rw.NegationChanged = true
	invalidate(rw, domain.CodeNegationLost, now, uniqueStrings(missingTokens), uniqueStrings(missingTargets),
		fmt.Sprintf("rewrite %q lost negation condition(s): marker(s)=%v target(s)=%v; pipeline stopped before recall",
			rw.ID, uniqueStrings(missingTokens), uniqueStrings(missingTargets)))
	return "lost"
}

func invalidate(rw *domain.RewriteVariant, code string, now time.Time, missingTokens, missingTargets []string, reason string) {
	rw.Status = domain.StatusInvalid
	rw.Invalidation = &domain.Invalidation{
		Code:           code,
		SnapshotID:     rw.SnapshotID,
		RewriteID:      rw.ID,
		MissingTokens:  missingTokens,
		MissingTargets: missingTargets,
		Reason:         reason,
		DetectedAt:     now,
	}
}

func matchConstraint(original domain.Constraint, got []domain.Constraint) (bool, bool) {
	found := false
	extra := false
	origValues := stringSet(original.Values)
	for _, c := range got {
		if c.Field != original.Field || c.Operator != original.Operator {
			continue
		}
		found = true
		values := stringSet(c.Values)
		for v := range origValues {
			if _, ok := values[v]; !ok {
				found = false
			}
		}
		for v := range values {
			if _, ok := origValues[v]; !ok {
				extra = true
			}
		}
	}
	return found, extra
}

func hasExtraValues(original, got []domain.Constraint) bool {
	orig := make(map[string]map[string]struct{})
	for _, c := range original {
		orig[c.Field+"|"+c.Operator] = stringSet(c.Values)
	}
	for _, c := range got {
		base, ok := orig[c.Field+"|"+c.Operator]
		if !ok {
			continue
		}
		for _, v := range c.Values {
			key := strings.ToLower(strings.TrimSpace(v))
			if _, exists := base[key]; !exists {
				return true
			}
		}
	}
	return false
}

func stringSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, v := range values {
		out[strings.ToLower(strings.TrimSpace(v))] = struct{}{}
	}
	return out
}

func negationTokens(negations []domain.Negation) []string {
	out := make([]string, 0, len(negations))
	for _, n := range negations {
		out = append(out, n.Token)
	}
	return out
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
