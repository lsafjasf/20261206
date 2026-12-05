package archive_test

import (
	"testing"
	"time"

	"rewriteguard/internal/archive"
	"rewriteguard/internal/domain"
)

func baseDoc() domain.ArchiveDocument {
	original := domain.OriginalQuery{
		Text:       "找不含坚果的零食",
		Normalized: domain.Normalize("找不含坚果的零食"),
		Language:   "zh",
		Source:     "mock",
		MockID:     "amb-neg-nuts",
		Negations: []domain.Negation{
			{Token: "不含", Phrase: "不含坚果", Target: "坚果", Language: "zh"},
		},
		Constraints: []domain.Constraint{
			{Field: "negation", Operator: "not_contains", Values: []string{"坚果"}, Negation: true, Token: "不含", Source: domain.SourceOriginal},
			{Field: "category", Operator: "in", Values: []string{"snack"}, Source: domain.SourceOriginal},
		},
	}
	digest := domain.ComputeSnapshotDigest(original)
	invalid := domain.Invalidation{
		Code:          domain.CodeNegationLost,
		SnapshotID:    "snap-1",
		RewriteID:     "rw-03-negation_relax",
		MissingTokens: []string{"不含"},
		Reason:        "rewrite lost negation marker",
		DetectedAt:    time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
	}
	record := domain.ArchiveRecord{
		RecordID:         "arc-1",
		SnapshotID:       "snap-1",
		SnapshotDigest:   digest,
		QueryFingerprint: original.Normalized,
		Original:         original,
		Status:           domain.SnapshotCompleted,
		ArchivedAt:       time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
		Validation: domain.Validation{Validated: true, Checks: []string{
			"original_question_preserved",
			"snapshot_shared_by_original_and_rewrites",
			"negation_guard:rw-01-synonym_expand=preserved",
			"negation_guard:rw-03-negation_relax=lost",
			"query_results_kept_per_source",
		}},
		Rewrites: []domain.RewriteVariant{
			{
				ID: "rw-01-synonym_expand", SnapshotID: "snap-1", SnapshotDigest: digest, Version: 1,
				Constraints: domain.CloneConstraints(original.Constraints), Status: domain.StatusValid,
			},
			{
				ID: "rw-03-negation_relax", SnapshotID: "snap-1", SnapshotDigest: digest, Version: 3,
				Constraints: []domain.Constraint{{Field: "category", Operator: "in", Values: []string{"snack"}}},
				Status:      domain.StatusInvalid, Invalidation: &invalid,
			},
		},
	}
	return domain.ArchiveDocument{
		SchemaVersion:  "1",
		UpdatedAt:      time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
		RewriteRecords: []domain.ArchiveRecord{record},
		Selections: []domain.Selection{
			{
				SelectionID: "sel-1", SnapshotID: "snap-1",
				ChosenVariantID: "rw-01-synonym_expand",
				ChosenLabel:     "synonym label",
				Operator:        "reviewer", Rationale: "preserved constraints",
				SelectedAt: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
				Validated:  true,
				ValidationChecks: []string{
					"variant_belongs_to_snapshot", "variant_version_valid", "variant_status_valid",
				},
			},
		},
		Invalidations: []domain.Invalidation{invalid},
	}
}

func TestValidArchivePasses(t *testing.T) {
	doc := baseDoc()
	doc.RewriteRecords[0].Rewrites[0].Label = "synonym label"
	got := archive.Validate(doc)
	if !got.Valid || len(got.Errors) != 0 {
		t.Fatalf("valid archive rejected: %+v", got)
	}
}

func TestDuplicateRewriteVersionsRejected(t *testing.T) {
	doc := baseDoc()
	doc.RewriteRecords[0].Rewrites[0].Label = "synonym label"
	doc.RewriteRecords[0].Rewrites[1].Version = 1
	got := archive.Validate(doc)
	if got.Valid {
		t.Fatalf("duplicate versions accepted")
	}
	if !contains(got.Errors, "duplicated") {
		t.Fatalf("unexpected errors: %v", got.Errors)
	}
}

func TestSelectionMustUseValidVersion(t *testing.T) {
	doc := baseDoc()
	doc.RewriteRecords[0].Rewrites[0].Label = "synonym label"
	doc.Selections[0].ChosenVariantID = "rw-03-negation_relax"
	doc.Selections[0].ChosenLabel = "negation relax"
	got := archive.Validate(doc)
	if got.Valid || !contains(got.Errors, "invalid rewrite") {
		t.Fatalf("invalid selection accepted: %+v", got)
	}
}

func TestInvalidationReasonRequired(t *testing.T) {
	doc := baseDoc()
	doc.RewriteRecords[0].Rewrites[0].Label = "synonym label"
	doc.Invalidations[0].Reason = ""
	doc.RewriteRecords[0].Rewrites[1].Invalidation.Reason = ""
	got := archive.Validate(doc)
	if got.Valid || !contains(got.Errors, "no reason") && !contains(got.Errors, "no invalidation reason") {
		t.Fatalf("missing reason accepted: %+v", got)
	}
}

func TestFingerprintMustMatchOriginal(t *testing.T) {
	doc := baseDoc()
	doc.RewriteRecords[0].Rewrites[0].Label = "synonym label"
	doc.RewriteRecords[0].QueryFingerprint = "tampered"
	got := archive.Validate(doc)
	if got.Valid || !contains(got.Errors, "query_fingerprint") {
		t.Fatalf("fingerprint mismatch accepted: %+v", got)
	}
}

func contains(values []string, needle string) bool {
	for _, v := range values {
		if len(needle) > 0 && containsFold(v, needle) {
			return true
		}
	}
	return false
}

func containsFold(a, b string) bool {
	if len(a) < len(b) {
		return false
	}
	for i := 0; i+len(b) <= len(a); i++ {
		if equalFold(a[i:i+len(b)], b) {
			return true
		}
	}
	return false
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
