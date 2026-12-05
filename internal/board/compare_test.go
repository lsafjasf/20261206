package board

import "testing"

func testStore() *Store {
	s := NewStore()
	for _, sm := range []Sample{
		{ID: "s1", Category: "math"},
		{ID: "s2", Category: "math"},
		{ID: "s3", Category: "code"},
		{ID: "s4", Category: "reasoning"},
	} {
		s.AddSample(sm)
	}
	add := func(model, sample string, score float64) {
		s.AddRecord(ScoreRecord{
			Model: model, SampleID: sample, EvalVersion: "v1",
			RefusalPolicy: RefusalZero, Score: score,
		})
	}
	add("alpha", "s1", 0.9)
	add("alpha", "s2", 0.8)
	add("alpha", "s3", 0.7)
	add("beta", "s1", 0.6)
	add("beta", "s2", 0.5)
	add("beta", "s4", 0.4)
	return s
}

func TestCompareCommonAndMissing(t *testing.T) {
	s := testStore()
	cmp := s.Compare("alpha", "beta", "v1", RefusalZero)
	if !cmp.Comparable {
		t.Fatalf("expected comparable, failures: %+v", cmp.Failures)
	}
	if got := len(cmp.CommonSamples); got != 2 {
		t.Fatalf("common samples = %d, want 2", got)
	}
	if len(cmp.MissingForB) != 1 || cmp.MissingForB[0] != "s3" {
		t.Fatalf("missing for B = %v, want [s3]", cmp.MissingForB)
	}
	if len(cmp.MissingForA) != 1 || cmp.MissingForA[0] != "s4" {
		t.Fatalf("missing for A = %v, want [s4]", cmp.MissingForA)
	}
	if len(cmp.MissingCatsForB) != 1 || cmp.MissingCatsForB[0] != "code" {
		t.Fatalf("missing cats for B = %v, want [code]", cmp.MissingCatsForB)
	}
	if len(cmp.MissingCatsForA) != 1 || cmp.MissingCatsForA[0] != "reasoning" {
		t.Fatalf("missing cats for A = %v, want [reasoning]", cmp.MissingCatsForA)
	}
}

func TestCompareUnknownModelNotBackfilled(t *testing.T) {
	s := testStore()
	cmp := s.Compare("alpha", "ghost", "v1", RefusalZero)
	if cmp.Comparable {
		t.Fatal("unknown model must not be comparable")
	}
	found := false
	for _, f := range cmp.Failures {
		if f.Code == FailUnknownModel {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unknown_model failure, got %+v", cmp.Failures)
	}
}

func TestCompareEvalVersionMismatch(t *testing.T) {
	s := testStore()
	cmp := s.Compare("alpha", "beta", "v2", RefusalZero)
	if cmp.Comparable {
		t.Fatal("different eval version must not be comparable")
	}
}

func TestCompareRefusalPolicyMismatch(t *testing.T) {
	s := testStore()
	cmp := s.Compare("alpha", "beta", "v1", RefusalExclude)
	if cmp.Comparable {
		t.Fatal("different refusal policy must not be comparable")
	}
}

func TestCompareMinOverlap(t *testing.T) {
	s := NewStore()
	s.MinOverlap = 2
	s.AddSample(Sample{ID: "s1", Category: "math"})
	s.AddSample(Sample{ID: "s2", Category: "math"})
	s.AddRecord(ScoreRecord{Model: "a", SampleID: "s1", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 1})
	s.AddRecord(ScoreRecord{Model: "b", SampleID: "s1", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 1})
	s.AddRecord(ScoreRecord{Model: "b", SampleID: "s2", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 1})
	cmp := s.Compare("a", "b", "v1", RefusalZero)
	if cmp.Comparable {
		t.Fatal("overlap below minimum must not be comparable")
	}
	if cmp.Failures[len(cmp.Failures)-1].Code != FailInsufficientOverlap {
		t.Fatalf("expected insufficient_overlap, got %+v", cmp.Failures)
	}
}
