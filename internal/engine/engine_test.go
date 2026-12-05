package engine

import (
	"testing"
	"time"

	"factcheck/internal/domain"
)

func mustTime(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		t.Fatalf("parse time %q: %v", raw, err)
	}
	return parsed
}

func fixedTime(raw string) time.Time {
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		panic(err)
	}
	return parsed
}

func sampleDataset() *domain.Dataset {
	return &domain.Dataset{
		Sources: []domain.Source{
			{ID: "A", Name: "A", Version: "v1", Published: fixedTime("2026-01-01T00:00:00Z"), Region: "CN"},
			{ID: "B", Name: "B", Version: "v1", Published: fixedTime("2026-02-01T00:00:00Z"), Region: "EU"},
			{ID: "C", Name: "C", Version: "v1", Published: fixedTime("2026-01-15T00:00:00Z"), Region: "GLOBAL"},
		},
		Retractions: []domain.Retraction{
			{ID: "R1", SourceID: "C", SourceVersion: "v1", RetractedAt: fixedTime("2026-03-01T00:00:00Z"), Reason: "flawed data"},
		},
		Claims:    []domain.Claim{{ID: "CL", Text: "claim", SentenceIDs: []string{"S1"}}},
		Sentences: []domain.Sentence{{ID: "S1", Text: "sentence"}},
		Evidence: []domain.Evidence{
			{ID: "E1", SentenceID: "S1", SourceID: "A", Version: "v1", Stance: domain.StanceSupport, RecordedAt: fixedTime("2026-01-02T00:00:00Z"), Regions: []string{"CN"}},
			{ID: "E2", SentenceID: "S1", SourceID: "B", Version: "v1", Stance: domain.StanceRefute, RecordedAt: fixedTime("2026-02-02T00:00:00Z"), Regions: []string{"EU", "CN"}},
			{ID: "E3", SentenceID: "S1", SourceID: "C", Version: "v1", Stance: domain.StanceSupport, RecordedAt: fixedTime("2026-01-16T00:00:00Z"), Regions: []string{"CN"}},
		},
		ArchivedConclusions: []domain.ArchivedConclusion{
			{ID: "AC1", SentenceID: "S1", Verdict: "support", DecidedAt: fixedTime("2026-01-20T00:00:00Z")},
		},
	}
}

func TestRecomputeKeepsConflictSideBySide(t *testing.T) {
	eng := New(sampleDataset())
	report, ok := eng.RecomputeClaim("CL", QueryContext{
		AsOf:   mustTime(t, "2026-12-01T00:00:00Z"),
		Region: "CN",
	})
	if !ok {
		t.Fatal("expected claim to be found")
	}
	sr := report.Sentences[0]
	if len(sr.Supporting) != 2 || len(sr.Refuting) != 1 {
		t.Fatalf("support/refute must both be retained, got %d/%d", len(sr.Supporting), len(sr.Refuting))
	}
	if !sr.Conflict.HasConflict {
		t.Fatal("expected conflict between applicable support and refute evidence")
	}
	if sr.Conflict.ApplicableSupportCount != 1 || sr.Conflict.ApplicableRefuteCount != 1 {
		t.Fatalf("unexpected applicable counts: %+v", sr.Conflict)
	}
	if sr.Conflict.RetractedCount != 1 || sr.Conflict.InapplicableCount != 1 {
		t.Fatalf("retracted/inapplicable tally wrong: %+v", sr.Conflict)
	}
	var retractedKept *EvidenceItem
	for i := range sr.Supporting {
		if sr.Supporting[i].EvidenceID == "E3" {
			retractedKept = &sr.Supporting[i]
		}
	}
	if retractedKept == nil || !retractedKept.Retracted || retractedKept.Applicability.Applicable {
		t.Fatalf("retracted evidence must remain visible but inapplicable: %+v", retractedKept)
	}
	if len(sr.Archived) != 1 || sr.Archived[0].ID != "AC1" {
		t.Fatal("archived conclusion must remain visible")
	}
}

func TestAsOfRetractionAndFutureWindow(t *testing.T) {
	eng := New(sampleDataset())
	report, ok := eng.RecomputeClaim("CL", QueryContext{
		AsOf:   mustTime(t, "2026-02-15T00:00:00Z"),
		Region: "CN",
	})
	if !ok {
		t.Fatal("expected claim to be found")
	}
	sr := report.Sentences[0]
	var preprint EvidenceItem
	for _, item := range sr.Supporting {
		if item.EvidenceID == "E3" {
			preprint = item
		}
	}
	if !preprint.Applicability.Applicable {
		t.Fatalf("preprint should apply before its retraction date: %+v", preprint.Applicability)
	}

	after, _ := eng.RecomputeClaim("CL", QueryContext{
		AsOf:   mustTime(t, "2026-04-15T00:00:00Z"),
		Region: "CN",
	})
	for _, item := range after.Sentences[0].Supporting {
		if item.EvidenceID == "E3" && item.Applicability.Applicable {
			t.Fatal("preprint must be inapplicable after its retraction date")
		}
	}

	early, _ := eng.RecomputeClaim("CL", QueryContext{
		AsOf:   mustTime(t, "2025-01-01T00:00:00Z"),
		Region: "CN",
	})
	state := early.Sentences[0].Conflict
	if state.ApplicableSupportCount != 0 || state.ApplicableRefuteCount != 0 {
		t.Fatalf("nothing published yet, all evidence must be inapplicable: %+v", state)
	}
	if state.InapplicableCount != 3 {
		t.Fatalf("expected 3 future/inapplicable items, got %d", state.InapplicableCount)
	}
}

func TestRegionMismatchIsRecordedAsCondition(t *testing.T) {
	eng := New(sampleDataset())
	report, _ := eng.RecomputeClaim("CL", QueryContext{
		AsOf:   mustTime(t, "2026-12-01T00:00:00Z"),
		Region: "EU",
	})
	sr := report.Sentences[0]
	if sr.Conflict.ApplicableSupportCount != 0 || sr.Conflict.ApplicableRefuteCount != 1 {
		t.Fatalf("EU query should only match EU refute evidence: %+v", sr.Conflict)
	}
}
