package validate_test

import (
	"testing"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/validate"
)

func asOf(s string) time.Time {
	t, err := time.ParseInLocation(domain.DateLayout, s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDraftReferenceValidationFixtures(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	rep := validate.New(ds, asOf("2026-12-06")).Run()

	byRef := map[string]validate.DraftRefResult{}
	for _, r := range rep.Drafts.Results {
		byRef[r.RefID] = r
	}

	if r := byRef["REF-001"]; r.Status != "valid" || len(r.Issues) != 0 {
		t.Fatalf("REF-001 should be valid, got %s %+v", r.Status, r.Issues)
	}
	if r := byRef["REF-002"]; r.Status != "valid" {
		t.Fatalf("REF-002 should be valid, got %s", r.Status)
	}
	if r := byRef["REF-010"]; r.Status != "warning" {
		t.Fatalf("REF-010 (expired 1.4.0) should be warning, got %s", r.Status)
	}
	if r := byRef["REF-011"]; r.Status != "invalid" || !hasCode(r.Issues, "unknown_version") {
		t.Fatalf("REF-011 should fail unknown_version, got %+v", r.Issues)
	}
	if r := byRef["REF-020"]; r.Status != "invalid" || !hasCode(r.Issues, "checksum_mismatch") {
		t.Fatalf("REF-020 should fail checksum_mismatch, got %+v", r.Issues)
	} else {
		cm := issueByCode(r.Issues, "checksum_mismatch")
		if cm.Actual != r.AssetSHA256 || cm.Expected == cm.Actual {
			t.Fatalf("checksum issue should carry expected/actual: %+v", cm)
		}
	}
	if r := byRef["REF-030"]; r.Status != "invalid" || !hasCode(r.Issues, "asset_missing") {
		t.Fatalf("REF-030 should fail asset_missing, got %+v", r.Issues)
	}

	if rep.Drafts.Valid != 3 || rep.Drafts.WithWarnings != 1 || rep.Drafts.Invalid != 3 {
		t.Fatalf("unexpected draft counts: %+v", rep.Drafts)
	}
}

func TestVersionSnapshotDigests(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	rep := validate.New(ds, asOf("2026-12-06")).Run()
	byID := map[string]validate.SnapshotResult{}
	for _, r := range rep.VersionSnapshots.Results {
		byID[r.SnapshotID] = r
	}
	for _, id := range []string{"SNAP-button-2.0.0", "SNAP-button-1.4.0", "SNAP-icon-button-1.2.0", "SNAP-switch-3.1.0", "SNAP-tabs-2.3.0"} {
		r := byID[id]
		if r.Status != "valid" {
			t.Fatalf("%s should validate, issues=%+v", id, r.Issues)
		}
		if r.RuleDigest != r.ComputedDigest || r.SnapshotDigest != r.ComputedSeal {
			t.Fatalf("%s digests do not match recomputation", id)
		}
	}
	bad := byID["SNAP-tabs-2.3.0-tampered"]
	if bad.Status != "invalid" || !hasCode(bad.Issues, "rule_digest_mismatch") {
		t.Fatalf("tampered snapshot should fail rule_digest_mismatch, got %+v", bad.Issues)
	}
	if rep.VersionSnapshots.Valid != 5 || rep.VersionSnapshots.Invalid != 1 {
		t.Fatalf("unexpected snapshot counts: %+v", rep.VersionSnapshots)
	}
}

func hasCode(issues []validate.Issue, code string) bool {
	return issueByCode(issues, code) != nil
}

func issueByCode(issues []validate.Issue, code string) *validate.Issue {
	for i := range issues {
		if issues[i].Code == code {
			return &issues[i]
		}
	}
	return nil
}
