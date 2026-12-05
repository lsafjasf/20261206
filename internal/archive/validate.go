// Package archive cross-checks rewrite versions, manual selections and
// invalidation reasons before the single JSON archive is written.
package archive

import (
	"fmt"
	"strings"

	"rewriteguard/internal/domain"
)

// Validate checks the whole archive as one unit.
func Validate(doc domain.ArchiveDocument) domain.ArchiveVerification {
	verification := domain.ArchiveVerification{
		Valid:         true,
		Records:       len(doc.RewriteRecords),
		Selections:    len(doc.Selections),
		Invalidations: len(doc.Invalidations),
	}
	addCheck := func(s string) { verification.Checks = append(verification.Checks, s) }
	fail := func(format string, args ...any) {
		verification.Valid = false
		verification.Errors = append(verification.Errors, fmt.Sprintf(format, args...))
	}

	if strings.TrimSpace(doc.SchemaVersion) == "" {
		fail("archive schema_version is empty")
	} else {
		addCheck("schema_version_present")
	}
	if doc.UpdatedAt.IsZero() {
		fail("archive updated_at is zero")
	} else {
		addCheck("updated_at_present")
	}

	records := make(map[string]domain.ArchiveRecord, len(doc.RewriteRecords))
	recordIDs := make(map[string]struct{}, len(doc.RewriteRecords))
	for _, rec := range doc.RewriteRecords {
		if rec.RecordID == "" || rec.SnapshotID == "" {
			fail("record with empty record_id or snapshot_id")
			continue
		}
		if _, ok := recordIDs[rec.RecordID]; ok {
			fail("duplicate record_id %q", rec.RecordID)
		}
		recordIDs[rec.RecordID] = struct{}{}
		if _, ok := records[rec.SnapshotID]; ok {
			fail("duplicate snapshot_id %q in archive", rec.SnapshotID)
		}
		records[rec.SnapshotID] = rec
		validateRecord(rec, addCheck, fail)
	}
	addCheck("rewrite_versions_archived_with_sources")

	selectionsBySnapshot := make(map[string]struct{}, len(doc.Selections))
	for _, sel := range doc.Selections {
		validateSelection(sel, records, selectionsBySnapshot, addCheck, fail)
	}
	addCheck("manual_selections_reference_valid_versions")

	for _, inv := range doc.Invalidations {
		if inv.SnapshotID == "" || inv.RewriteID == "" {
			fail("invalidation with empty snapshot_id or rewrite_id")
			continue
		}
		if strings.TrimSpace(inv.Reason) == "" {
			fail("invalidation for %s has no reason", inv.RewriteID)
		}
		rec, ok := records[inv.SnapshotID]
		if !ok {
			fail("invalidation references unknown snapshot %q", inv.SnapshotID)
			continue
		}
		rw, ok := findRewrite(rec.Rewrites, inv.RewriteID)
		if !ok {
			fail("invalidation references unknown rewrite %q", inv.RewriteID)
			continue
		}
		if rw.Status != domain.StatusInvalid || rw.Invalidation == nil {
			fail("invalidation references rewrite %q that is not invalid", inv.RewriteID)
			continue
		}
		if rw.Invalidation.Code != inv.Code {
			fail("invalidation code mismatch for %q: record=%q archive=%q", inv.RewriteID, rw.Invalidation.Code, inv.Code)
		}
	}
	addCheck("invalidation_reasons_cross_checked")

	return verification
}

func validateRecord(rec domain.ArchiveRecord, addCheck func(string), fail func(string, ...any)) {
	if strings.TrimSpace(rec.Original.Text) == "" {
		fail("record %q has no original question", rec.SnapshotID)
		return
	}
	if rec.QueryFingerprint != domain.Normalize(rec.Original.Text) {
		fail("record %q query_fingerprint does not match original text", rec.SnapshotID)
	}
	if rec.SnapshotDigest == "" {
		fail("record %q has no snapshot digest", rec.SnapshotID)
	} else if want := domain.ComputeSnapshotDigest(rec.Original); rec.SnapshotDigest != want {
		fail("record %q snapshot digest does not match original", rec.SnapshotID)
	}
	if !rec.Validation.Validated {
		fail("record %q was archived without validation", rec.SnapshotID)
	}
	if !hasCheck(rec.Validation.Checks, "original_question_preserved") {
		fail("record %q is missing original_question_preserved check", rec.SnapshotID)
	}
	if !hasCheck(rec.Validation.Checks, "snapshot_shared_by_original_and_rewrites") {
		fail("record %q is missing shared snapshot check", rec.SnapshotID)
	}
	switch rec.Status {
	case domain.SnapshotReady, domain.SnapshotCompleted, domain.SnapshotStopped:
	default:
		fail("record %q has unknown status %q", rec.SnapshotID, rec.Status)
	}
	if rec.Status == domain.SnapshotStopped && !hasCheck(rec.Validation.Checks, "execution_stopped_before_recall") {
		fail("stopped record %q is missing execution_stopped_before_recall", rec.SnapshotID)
	}
	if rec.Status == domain.SnapshotCompleted && !hasCheck(rec.Validation.Checks, "query_results_kept_per_source") {
		fail("completed record %q is missing per-source query check", rec.SnapshotID)
	}
	if len(rec.Rewrites) == 0 {
		fail("record %q has no rewrite versions", rec.SnapshotID)
		return
	}
	versions := make(map[int]string, len(rec.Rewrites))
	for _, rw := range rec.Rewrites {
		if rw.SnapshotID != rec.SnapshotID || rw.SnapshotDigest != rec.SnapshotDigest {
			fail("rewrite %q does not share snapshot %q", rw.ID, rec.SnapshotID)
		}
		if rw.Version <= 0 {
			fail("rewrite %q has invalid version %d", rw.ID, rw.Version)
		} else if other, ok := versions[rw.Version]; ok {
			fail("rewrite version %d duplicated by %q and %q", rw.Version, other, rw.ID)
		} else {
			versions[rw.Version] = rw.ID
		}
		if len(rw.Constraints) == 0 {
			fail("rewrite %q has no explicit constraints", rw.ID)
		}
		if !hasAnyPrefix(rec.Validation.Checks, "negation_guard:"+rw.ID+"=") {
			fail("rewrite %q has no negation guard check", rw.ID)
		}
		switch rw.Status {
		case domain.StatusValid:
			if rw.Invalidation != nil {
				fail("valid rewrite %q carries an invalidation", rw.ID)
			}
		case domain.StatusInvalid:
			if rw.Invalidation == nil || strings.TrimSpace(rw.Invalidation.Reason) == "" {
				fail("invalid rewrite %q has no invalidation reason", rw.ID)
			}
		default:
			fail("rewrite %q has unknown status %q", rw.ID, rw.Status)
		}
	}
	addCheck("record:" + rec.SnapshotID + ":constraints_and_versions_valid")
}

func validateSelection(
	sel domain.Selection,
	records map[string]domain.ArchiveRecord,
	seen map[string]struct{},
	addCheck func(string),
	fail func(string, ...any),
) {
	if sel.SelectionID == "" {
		fail("selection has empty selection_id")
	}
	if sel.SnapshotID == "" {
		fail("selection has empty snapshot_id")
		return
	}
	if _, ok := seen[sel.SnapshotID]; ok {
		fail("snapshot %q has more than one manual selection", sel.SnapshotID)
	}
	seen[sel.SnapshotID] = struct{}{}
	if strings.TrimSpace(sel.Operator) == "" {
		fail("selection for %q has no operator", sel.SnapshotID)
	}
	if strings.TrimSpace(sel.Rationale) == "" {
		fail("selection for %q has no rationale", sel.SnapshotID)
	}
	if !sel.Validated {
		fail("selection for %q was not validated", sel.SnapshotID)
	}
	if len(sel.ValidationChecks) == 0 {
		fail("selection for %q has no validation checks", sel.SnapshotID)
	}
	rec, ok := records[sel.SnapshotID]
	if !ok {
		fail("selection references unknown snapshot %q", sel.SnapshotID)
		return
	}
	if rec.Status == domain.SnapshotStopped {
		fail("selection references stopped snapshot %q", sel.SnapshotID)
	}
	rw, ok := findRewrite(rec.Rewrites, sel.ChosenVariantID)
	if !ok {
		fail("selection references unknown rewrite %q", sel.ChosenVariantID)
		return
	}
	if rw.Status != domain.StatusValid || rw.Invalidation != nil {
		fail("selection chose invalid rewrite %q", sel.ChosenVariantID)
	}
	if sel.ChosenLabel != rw.Label {
		fail("selection label %q does not match rewrite label %q", sel.ChosenLabel, rw.Label)
	}
	addCheck("selection:" + sel.SelectionID + ":validated")
}

func findRewrite(variants []domain.RewriteVariant, id string) (domain.RewriteVariant, bool) {
	for _, rw := range variants {
		if rw.ID == id {
			return rw, true
		}
	}
	return domain.RewriteVariant{}, false
}

func hasCheck(checks []string, want string) bool {
	for _, check := range checks {
		if check == want {
			return true
		}
	}
	return false
}

func hasAnyPrefix(checks []string, prefix string) bool {
	for _, check := range checks {
		if strings.HasPrefix(check, prefix) {
			return true
		}
	}
	return false
}
