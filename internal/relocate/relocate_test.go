package relocate

import (
	"testing"
	"time"

	"github.com/lsafjasf/20261206/internal/mock"
	"github.com/lsafjasf/20261206/internal/model"
)

func newTestEngine(t *testing.T) (*Engine, []model.Annotation) {
	t.Helper()
	return NewEngine(mock.NewVersions()), mock.NewAnnotations()
}

func findItem(b model.Batch, id string) model.RelocationItem {
	for _, item := range b.Items {
		if item.AnnotationID == id {
			return item
		}
	}
	return model.RelocationItem{}
}

func TestRunRelocationV1ToV2(t *testing.T) {
	engine, anns := newTestEngine(t)
	batch := engine.Run("doc-1", "doc-1-v1", "doc-1-v2", "carol", anns, time.Now())

	// ann-1: payment paragraph moved from page 1 to page 1 but number 2->3,
	// unique cross/same page hash hit.
	ann1 := findItem(batch, "ann-1")
	if ann1.Status != model.StatusRelocated || ann1.To == nil {
		t.Fatalf("ann-1 should relocate, got status=%s to=%v", ann1.Status, ann1.To)
	}
	if ann1.To.ParagraphID != "v2-p3" || ann1.To.ParagraphNumber != "3" {
		t.Fatalf("ann-1 landed on %v, want v2-p3/#3", ann1.To)
	}
	if ann1.OriginalText == "" {
		t.Fatal("original annotation text must be retained on the item")
	}

	// ann-2: edited dispute clause -> no exact hash, fuzzy candidate pending.
	ann2 := findItem(batch, "ann-2")
	if ann2.Status != model.StatusPending {
		t.Fatalf("ann-2 should be pending, got %s", ann2.Status)
	}
	if len(ann2.Candidates) == 0 || ann2.Candidates[0].ParagraphID != "v2-p6" {
		t.Fatalf("ann-2 should suggest v2-p6, got %+v", ann2.Candidates)
	}

	// ann-3: appendix paragraph duplicated -> ambiguous, pending.
	ann3 := findItem(batch, "ann-3")
	if ann3.Status != model.StatusPending || ann3.To != nil {
		t.Fatalf("ann-3 must stay pending without a target, got %+v", ann3)
	}
	exactHits := 0
	for _, c := range ann3.Candidates {
		if c.Exact {
			exactHits++
		}
	}
	if exactHits != 2 {
		t.Fatalf("ann-3 needs two exact duplicate candidates, got %d", exactHits)
	}

	// ann-8: legacy paragraph deleted in v2 -> pending, no candidates.
	ann8 := findItem(batch, "ann-8")
	if ann8.Status != model.StatusPending || len(ann8.Candidates) != 0 {
		t.Fatalf("ann-8 should be pending with no candidates, got %+v", ann8)
	}
	if ann8.OriginalText == "" {
		t.Fatal("pending annotation must retain its original text")
	}

	// ann-5 and ann-6 both anchor the effective clause -> conflict.
	for _, id := range []string{"ann-5", "ann-6"} {
		item := findItem(batch, id)
		if !item.Conflict || item.Status != model.StatusPending {
			t.Fatalf("%s should be a conflicting pending item, got %+v", id, item)
		}
	}

	if len(batch.ConflictIDs) != 2 {
		t.Fatalf("want 2 conflict ids, got %v", batch.ConflictIDs)
	}
	if len(batch.RelocatedIDs) == 0 || len(batch.PendingIDs) == 0 {
		t.Fatal("batch should contain both relocated and pending annotations")
	}
}

func TestScannedVersionYieldsFuzzyPending(t *testing.T) {
	engine, anns := newTestEngine(t)
	batch := engine.Run("doc-1", "doc-1-v1", "doc-1-v3", "carol", anns, time.Now())

	// ann-4 NDA paragraph: OCR changed the last character, hash mismatch,
	// so it can never auto-relocate on a scanned page.
	ann4 := findItem(batch, "ann-4")
	if ann4.Status != model.StatusPending {
		t.Fatalf("scanned OCR match must stay pending, got %s", ann4.Status)
	}
	found := false
	for _, c := range ann4.Candidates {
		if c.ParagraphID == "v3-p4" && !c.Exact && c.Similarity < 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected fuzzy OCR candidate v3-p4, got %+v", ann4.Candidates)
	}

	// Everything in v3 is scanned, so no item may be auto-relocated.
	for _, item := range batch.Items {
		if item.Status == model.StatusRelocated {
			t.Fatalf("%s auto-relocated on scanned version", item.AnnotationID)
		}
	}
}

func TestUnknownTargetVersion(t *testing.T) {
	engine, anns := newTestEngine(t)
	batch := engine.Run("doc-1", "doc-1-v1", "missing", "carol", anns, time.Now())
	for _, item := range batch.Items {
		if item.Status != model.StatusPending {
			t.Fatalf("all items pending for missing version, got %s", item.Status)
		}
	}
}
