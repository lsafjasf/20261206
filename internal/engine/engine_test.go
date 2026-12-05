package engine_test

import (
	"testing"
	"time"

	"reviewd/internal/engine"
	"reviewd/internal/model"
	"reviewd/internal/store"
)

func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(st)
	e.SetClock(func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) })
	return e
}

func TestContradictionDetectedByVersion(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "r1", Fragment: "intro", Level: model.LevelLow, Threshold: 0.2})
	e.RegisterRule(model.Rule{ID: "r2", Fragment: "intro", Level: model.LevelHigh, Threshold: 0.8})

	conflicts := e.Conflicts("r2", 1)
	if len(conflicts) != 1 {
		t.Fatalf("want 1 conflict for r2@v1, got %d", len(conflicts))
	}
	if conflicts[0].Kind != model.ConflictContradiction {
		t.Fatalf("want contradiction, got %s", conflicts[0].Kind)
	}
	if got := e.Conflicts("r2", 99); len(got) != 0 {
		t.Fatalf("version filter should exclude unknown versions, got %d", len(got))
	}
}

func TestDuplicateDetected(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "r1", Fragment: "body", Level: model.LevelLow, Threshold: 0.2})
	e.RegisterRule(model.Rule{ID: "r2", Fragment: "body", Level: model.LevelLow, Threshold: 0.4})

	conflicts := e.Conflicts("", 0)
	if len(conflicts) != 1 || conflicts[0].Kind != model.ConflictDuplicate {
		t.Fatalf("want one duplicate conflict, got %+v", conflicts)
	}
}

func TestNoAveragingOnConflict(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "r1", Fragment: "intro", Level: model.LevelLow, Threshold: 0.2})
	e.RegisterRule(model.Rule{ID: "r2", Fragment: "intro", Level: model.LevelHigh, Threshold: 0.8})
	e.AddSample(model.Sample{
		ID: "s1",
		Reviews: []model.Review{
			{Reviewer: "a", RuleID: "r1", RuleVersion: 1, Level: model.LevelLow, Score: 0.1, Reference: "d1"},
			{Reviewer: "b", RuleID: "r2", RuleVersion: 1, Level: model.LevelHigh, Score: 0.9, Reference: "d2"},
		},
	})

	judgments, err := e.Evaluate("s1")
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range judgments {
		if j.Outcome != "needs-adjudication" {
			t.Fatalf("conflicting review must not be averaged: %+v", j)
		}
		if j.Score != 0 {
			t.Fatalf("score must be withheld, got %v", j.Score)
		}
	}
}

func TestUpdateArchivesOldThreshold(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "r1", Fragment: "intro", Level: model.LevelLow, Threshold: 0.2})
	next, err := e.UpdateRule("r1", model.Rule{Fragment: "intro", Level: model.LevelLow, Threshold: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if next.Version != 2 {
		t.Fatalf("want version 2, got %d", next.Version)
	}
}

func TestRerunOnlyDependentSamples(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "base", Fragment: "intro", Level: model.LevelLow, Threshold: 0.2})
	e.RegisterRule(model.Rule{ID: "child", Fragment: "outro", Level: model.LevelLow, Threshold: 0.2, DependsOn: []string{"base"}})
	e.AddSample(model.Sample{ID: "dep", Reviews: []model.Review{
		{Reviewer: "a", RuleID: "base", RuleVersion: 1, Level: model.LevelLow, Score: 0.1},
	}})
	e.AddSample(model.Sample{ID: "via-child", Reviews: []model.Review{
		{Reviewer: "a", RuleID: "child", RuleVersion: 1, Level: model.LevelLow, Score: 0.1},
	}})
	e.AddSample(model.Sample{ID: "unrelated", Reviews: []model.Review{
		{Reviewer: "a", RuleID: "other", RuleVersion: 1, Level: model.LevelLow, Score: 0.1},
	}})

	if _, err := e.UpdateRule("base", model.Rule{Fragment: "intro", Level: model.LevelLow, Threshold: 0.9}); err != nil {
		t.Fatal(err)
	}
	judgments, err := e.Rerun("base")
	if err != nil {
		t.Fatal(err)
	}
	if len(judgments) != 1 || judgments[0].SampleID != "dep" {
		t.Fatalf("rerun should re-judge only direct dependents, got %+v", judgments)
	}
	if judgments[0].RuleVersion != 2 {
		t.Fatalf("rerun must use latest version, got v%d", judgments[0].RuleVersion)
	}
	dep, _ := e.Sample("dep")
	if len(dep.Judgments) != 1 {
		t.Fatalf("history must be append-only, got %d judgments", len(dep.Judgments))
	}
	unrelated, _ := e.Sample("unrelated")
	if len(unrelated.Judgments) != 0 {
		t.Fatalf("unrelated sample must not be rerun, got %+v", unrelated.Judgments)
	}
}

func TestAdjudicateAppendsManualJudgments(t *testing.T) {
	e := newEngine(t)
	e.RegisterRule(model.Rule{ID: "r1", Fragment: "intro", Level: model.LevelLow, Threshold: 0.2})
	e.RegisterRule(model.Rule{ID: "r2", Fragment: "intro", Level: model.LevelHigh, Threshold: 0.8})
	e.AddSample(model.Sample{ID: "s1", Reviews: []model.Review{
		{Reviewer: "a", RuleID: "r1", RuleVersion: 1, Level: model.LevelLow, Score: 0.1, Reference: "d"},
	}})

	a, err := e.Adjudicate("conflict-intro", "reviewer-x", model.LevelMedium, "manual call")
	if err != nil {
		t.Fatal(err)
	}
	if a.Batch != 1 {
		t.Fatalf("want batch 1, got %d", a.Batch)
	}
	conflicts := e.Conflicts("", 0)
	if conflicts[0].Status != "adjudicated" {
		t.Fatalf("conflict should be adjudicated, got %s", conflicts[0].Status)
	}
	s, _ := e.Sample("s1")
	if len(s.Judgments) != 2 || !s.Judgments[0].Manual {
		t.Fatalf("want 2 manual judgments appended, got %+v", s.Judgments)
	}
}
