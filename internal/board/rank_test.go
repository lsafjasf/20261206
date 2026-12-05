package board

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRankCredibleIntervals(t *testing.T) {
	s := NewStore()
	for _, id := range []string{"s1", "s2", "s3", "s4"} {
		s.AddSample(Sample{ID: id, Category: "math"})
	}
	// alpha clearly strong, beta clearly weak, gamma identical to beta.
	scores := map[string][]float64{
		"alpha": {0.95, 0.9, 0.92, 0.94},
		"beta":  {0.3, 0.32, 0.28, 0.31},
		"gamma": {0.3, 0.32, 0.28, 0.31},
	}
	for m, ss := range scores {
		for i, sc := range ss {
			s.AddRecord(ScoreRecord{
				Model: m, SampleID: []string{"s1", "s2", "s3", "s4"}[i],
				EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: sc,
			})
		}
	}
	res := s.Rank("v1", RefusalZero)
	if len(res.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(res.Entries))
	}
	if res.Entries[0].Model != "alpha" {
		t.Fatalf("top model = %s, want alpha", res.Entries[0].Model)
	}
	var alpha, beta RankEntry
	for _, e := range res.Entries {
		switch e.Model {
		case "alpha":
			alpha = e
		case "beta":
			beta = e
		}
	}
	if alpha.RankLow != 1 || alpha.RankHigh != 1 {
		t.Fatalf("alpha rank interval = [%d,%d], want [1,1]", alpha.RankLow, alpha.RankHigh)
	}
	// beta and gamma tie: each can be rank 2 or 3.
	if beta.RankLow != 2 || beta.RankHigh != 3 {
		t.Fatalf("beta rank interval = [%d,%d], want [2,3]", beta.RankLow, beta.RankHigh)
	}
}

func TestRankExcludesUnknownAndOtherScopes(t *testing.T) {
	s := NewStore()
	s.AddSample(Sample{ID: "s1", Category: "math"})
	s.AddRecord(ScoreRecord{Model: "a", SampleID: "s1", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 0.5})
	res := s.Rank("v1", RefusalZero)
	for _, e := range res.Entries {
		if e.Model == "ghost" {
			t.Fatal("unknown model must never appear in ranking")
		}
	}
	res2 := s.Rank("v2", RefusalZero)
	if len(res2.Entries) != 0 {
		t.Fatalf("no records for v2, want empty ranking, got %+v", res2.Entries)
	}
}

func TestWithdrawRecomputesOnlyAffectedScopes(t *testing.T) {
	s := NewStore()
	s.AddSample(Sample{ID: "s1", Category: "math"})
	s.AddSample(Sample{ID: "s2", Category: "code"})
	s.AddRecord(ScoreRecord{Model: "a", SampleID: "s1", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 0.9})
	s.AddRecord(ScoreRecord{Model: "b", SampleID: "s1", EvalVersion: "v1", RefusalPolicy: RefusalZero, Score: 0.4})
	s.AddRecord(ScoreRecord{Model: "a", SampleID: "s2", EvalVersion: "v2", RefusalPolicy: RefusalZero, Score: 0.8})

	fs := &FileStore{Dir: filepath.Join(t.TempDir(), "data")}
	res, err := s.WithdrawSample(fs, "s1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RecomputedScopes) != 1 || res.RecomputedScopes[0] != "v1|zero" {
		t.Fatalf("recomputed scopes = %v, want [v1|zero]", res.RecomputedScopes)
	}
	snaps, err := fs.LoadSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].Reason != "withdrawal:s1" {
		t.Fatalf("snapshots = %+v", snaps)
	}
	// Withdrawn sample no longer contributes to ranking.
	rank := s.Rank("v1", RefusalZero)
	if len(rank.Entries) != 0 {
		t.Fatalf("withdrawn sample still counted: %+v", rank.Entries)
	}
}

func TestSnapshotAndExceptionRoundTrip(t *testing.T) {
	fs := &FileStore{Dir: t.TempDir()}
	ex := Exception{ID: "ex1", Author: "ops", Model: "a", Action: "exclude_model", Reason: "contamination"}
	if err := fs.SaveException(ex); err != nil {
		t.Fatal(err)
	}
	exs, err := fs.LoadExceptions()
	if err != nil || len(exs) != 1 || exs[0].ID != "ex1" {
		t.Fatalf("exceptions = %+v err=%v", exs, err)
	}
}
