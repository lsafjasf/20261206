package store_test

import (
	"testing"

	"boundarysvc/internal/mock"
	"boundarysvc/internal/model"
	"boundarysvc/internal/store"
)

func setup(t *testing.T) (*store.Store, string, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.AddPattern("empty-input", "failures on empty or whitespace input")
	if err != nil {
		t.Fatal(err)
	}
	e, err := st.AddEvidence(p.ID, "  hello  ", "prod-log:req-42")
	if err != nil {
		t.Fatal(err)
	}
	return st, p.ID, e.ID
}

func TestEvidenceRequiresSource(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := st.AddPattern("p", "")
	if _, err := st.AddEvidence(p.ID, "x", ""); err != store.ErrMissingSource {
		t.Fatalf("want ErrMissingSource, got %v", err)
	}
}

func TestMockChecksState(t *testing.T) {
	st, _, evID := setup(t)
	g := mock.New(st)
	if _, err := g.Perturb("ev-missing"); err == nil {
		t.Fatal("want state-check error for missing evidence")
	}
	vars, err := g.Perturb(evID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vars) == 0 {
		t.Fatal("want variants")
	}
	for i, v := range vars {
		if v.Version != i+1 {
			t.Fatalf("variant version = %d, want %d", v.Version, i+1)
		}
		if v.Generator != "local-mock" {
			t.Fatalf("generator = %q", v.Generator)
		}
	}
}

func TestDuplicateContentMerges(t *testing.T) {
	st, patID, evID := setup(t)
	g := mock.New(st)
	vars, err := g.Perturb(evID)
	if err != nil {
		t.Fatal(err)
	}
	c1, created1, err := st.AddCandidate(patID, evID, vars[0].ID, "cluster suggests trim boundary")
	if err != nil || !created1 {
		t.Fatalf("first candidate: created=%v err=%v", created1, err)
	}
	// A second variant with identical content must merge, not duplicate.
	v2, err := st.AddVariant(evID, vars[0].Content, "local-mock", "manual replay")
	if err != nil {
		t.Fatal(err)
	}
	c2, created2, err := st.AddCandidate(patID, evID, v2.ID, "duplicate of trim boundary")
	if err != nil {
		t.Fatal(err)
	}
	if created2 || c2.ID != c1.ID {
		t.Fatalf("want merge into %s, got created=%v id=%s", c1.ID, created2, c2.ID)
	}
	if len(c2.MergedFrom) != 1 || c2.MergedFrom[0] != v2.ID {
		t.Fatalf("merged_from = %v", c2.MergedFrom)
	}
}

func TestReviewFlowAndArchive(t *testing.T) {
	st, patID, evID := setup(t)
	g := mock.New(st)
	vars, err := g.Perturb(evID)
	if err != nil {
		t.Fatal(err)
	}
	keep, _, err := st.AddCandidate(patID, evID, vars[0].ID, "trim boundary")
	if err != nil {
		t.Fatal(err)
	}
	drop, _, err := st.AddCandidate(patID, evID, vars[1].ID, "pad boundary")
	if err != nil {
		t.Fatal(err)
	}
	if keep.Stage != model.StagePending {
		t.Fatalf("stage = %s", keep.Stage)
	}
	// Rejection requires a reason.
	if _, err := st.Review(drop.ID, "reject", "", "alice"); err == nil {
		t.Fatal("want error for missing rejection reason")
	}
	v1 := st.Version()
	if _, err := st.Review(drop.ID, "reject", "padding is in-distribution", "alice"); err != nil {
		t.Fatal(err)
	}
	entries, err := st.Archive(v1)
	if err != nil {
		t.Fatal(err)
	}
	var gens, rejs int
	for _, e := range entries {
		if e.Version != v1 {
			t.Fatalf("entry version = %d, want %d", e.Version, v1)
		}
		switch e.Kind {
		case "generation":
			gens++
		case "rejection":
			rejs++
			if e.Reason != "padding is in-distribution" || e.CandidateID != drop.ID {
				t.Fatalf("bad rejection entry: %+v", e)
			}
		}
	}
	if gens != 2 || rejs != 1 {
		t.Fatalf("archive: gens=%d rejs=%d", gens, rejs)
	}
	// Accept bumps the dataset version; reviewed items are locked.
	if _, err := st.Review(keep.ID, "accept", "", "alice"); err != nil {
		t.Fatal(err)
	}
	if st.Version() != v1+1 {
		t.Fatalf("version = %d, want %d", st.Version(), v1+1)
	}
	if _, err := st.Review(keep.ID, "reject", "again", "bob"); err != store.ErrBadStage {
		t.Fatalf("want ErrBadStage, got %v", err)
	}
}

func TestCandidateRetainsEvidenceAndVariantVersion(t *testing.T) {
	st, patID, evID := setup(t)
	g := mock.New(st)
	vars, err := g.Perturb(evID)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := st.AddCandidate(patID, evID, vars[2].ID, "empty boundary")
	if err != nil {
		t.Fatal(err)
	}
	if c.EvidenceID != evID || c.VariantVersion != vars[2].Version {
		t.Fatalf("candidate lost provenance: %+v", c)
	}
}
