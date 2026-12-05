package engine

import (
	"errors"
	"testing"
	"time"

	"contractobligations/internal/domain"
	"contractobligations/internal/store"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time {
	f.t = f.t.Add(time.Second)
	return f.t
}

func newTestEngine(t *testing.T) (*Engine, *store.Store, *fakeClock) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	eng, err := New(st)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	clock := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	eng.clock = clock.now
	if _, err := eng.CreateContract(domain.Contract{ID: "k1", Name: "master agreement", Version: "1"}); err != nil {
		t.Fatalf("contract: %v", err)
	}
	return eng, st, clock
}

func clauseInput(id string, kind domain.ClauseKind, text string, priority int, refs, excepts []string) ClauseInput {
	return ClauseInput{
		ID:         id,
		ContractID: "k1",
		Kind:       kind,
		Text:       text,
		Priority:   priority,
		RefIDs:     refs,
		ExceptIDs:  excepts,
		Source:     domain.Provenance{Origin: "test", Document: "contract.pdf", Locator: "§" + id},
	}
}

func TestCycleDetectionAndRecheck(t *testing.T) {
	eng, _, _ := newTestEngine(t)

	if _, _, err := eng.AddClause(clauseInput("b", domain.KindObligation, "b", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("a", domain.KindObligation, "a", 1, []string{"b"}, nil)); err != nil {
		t.Fatal(err)
	}
	if cycles := len(eng.CurrentCycles()); cycles != 0 {
		t.Fatalf("expected no cycle yet, got %d", cycles)
	}

	// Revision creates a -> b -> a: cycle detection must re-run.
	_, result, err := eng.UpdateClause("b", clauseInput("b", domain.KindObligation, "b", 1, []string{"a"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cycles) != 1 || len(result.NewCycleIDs) != 1 {
		t.Fatalf("expected one new cycle, got %+v", result)
	}
	view, err := eng.ObligationView("a")
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != domain.StatusCyclic {
		t.Fatalf("expected cyclic status, got %q", view.Status)
	}

	// Break the cycle again.
	_, result, err = eng.UpdateClause("b", clauseInput("b", domain.KindObligation, "b", 1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cycles) != 0 || len(result.NewCycleIDs) != 0 {
		t.Fatalf("cycle should be gone, got %+v", result)
	}
	view, _ = eng.ObligationView("a")
	if view.Status == domain.StatusCyclic {
		t.Fatal("cyclic status must clear after cycle removal")
	}
}

func TestIncrementalRecomputeOnlyAffected(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("b", domain.KindObligation, "b", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("a", domain.KindObligation, "a", 1, []string{"b"}, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("c", domain.KindObligation, "c", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}

	_, result, err := eng.UpdateClause("b", clauseInput("b", domain.KindObligation, "b updated", 1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"a": true, "b": true}
	if len(result.RecomputedIDs) != len(want) {
		t.Fatalf("expected only a and b recomputed, got %v", result.RecomputedIDs)
	}
	for _, id := range result.RecomputedIDs {
		if !want[id] {
			t.Fatalf("unexpected recomputed clause %q", id)
		}
	}
	view, _ := eng.ObligationView("a")
	if view.RecomputeGeneration != result.Generation {
		t.Fatalf("a should be recomputed in generation %d, got %d", result.Generation, view.RecomputeGeneration)
	}
	untouched, _ := eng.ObligationView("c")
	if untouched.RecomputeGeneration == result.Generation {
		t.Fatal("c must not be recomputed")
	}
}

func TestDeleteDanglingReferenceGuard(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("b", domain.KindObligation, "b", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("a", domain.KindObligation, "a", 1, []string{"b"}, nil)); err != nil {
		t.Fatal(err)
	}

	if _, err := eng.DeleteClause("b"); !errors.Is(err, ErrClauseInUse) {
		t.Fatalf("expected ErrClauseInUse, got %v", err)
	}
	if _, _, err := eng.UpdateClause("a", clauseInput("a", domain.KindObligation, "a", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.DeleteClause("b"); err != nil {
		t.Fatalf("delete after reference removal should succeed: %v", err)
	}
	if _, err := eng.ObligationView("b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected obligation removed, got %v", err)
	}
}

func TestUnknownReferenceRejected(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	_, _, err := eng.AddClause(clauseInput("a", domain.KindObligation, "a", 1, []string{"ghost"}, nil))
	if !errors.Is(err, ErrDanglingRef) {
		t.Fatalf("expected ErrDanglingRef, got %v", err)
	}
}
