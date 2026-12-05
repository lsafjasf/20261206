package engine

import (
	"errors"
	"testing"

	"contractobligations/internal/domain"
)

func TestExceptionPrecedenceAndOverrides(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("o1", domain.KindObligation, "pay on delivery", 5, nil, nil)); err != nil {
		t.Fatal(err)
	}
	// Lower priority exception is overridden by the obligation.
	if _, _, err := eng.AddClause(clauseInput("low", domain.KindException, "force majeure", 1, nil, []string{"o1"})); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if view.Status != domain.StatusActive {
		t.Fatalf("lower-priority exception must not except, got %q", view.Status)
	}
	if len(view.OverriddenExceptionIDs) != 1 || view.OverriddenExceptionIDs[0] != "low" {
		t.Fatalf("expected overridden exception, got %v", view.OverriddenExceptionIDs)
	}

	// Higher priority exception wins.
	if _, _, err := eng.AddClause(clauseInput("high", domain.KindException, "regulatory hold", 9, nil, []string{"o1"})); err != nil {
		t.Fatal(err)
	}
	view, _ = eng.ObligationView("o1")
	if view.Status != domain.StatusExcepted {
		t.Fatalf("expected excepted, got %q", view.Status)
	}
}

func TestEqualPriorityConflictWithProvenance(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("o1", domain.KindObligation, "o", 5, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("e1", domain.KindException, "e1", 5, nil, []string{"o1"})); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if view.Status != domain.StatusConflicted || len(view.Conflicts) == 0 {
		t.Fatalf("expected conflict, got %+v", view)
	}
	conflicts := eng.Conflicts()
	if len(conflicts) != 1 {
		t.Fatalf("expected one global conflict report, got %d", len(conflicts))
	}
	if len(conflicts[0].Sources) == 0 {
		t.Fatal("conflict must carry provenance sources")
	}
}

func TestMultipleEqualExceptionsConflict(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("o1", domain.KindObligation, "o", 5, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("e1", domain.KindException, "e1", 8, nil, []string{"o1"})); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eng.AddClause(clauseInput("e2", domain.KindException, "e2", 8, nil, []string{"o1"})); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if view.Status != domain.StatusConflicted {
		t.Fatalf("expected conflict between equal exceptions, got %q", view.Status)
	}
}

func TestAmbiguityExtractionAndProvenance(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	in := clauseInput("o1", domain.KindObligation, "provide reasonable and timely assistance", 3, nil, nil)
	if _, _, err := eng.AddClause(in); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if !view.Ambiguous || len(view.AmbiguityReasons) != 2 {
		t.Fatalf("expected two ambiguity reasons, got %+v", view.AmbiguityReasons)
	}
	if len(view.Sources) != 1 || view.Sources[0].Locator != "§o1" {
		t.Fatalf("obligation must present its provenance, got %+v", view.Sources)
	}
	ext, err := eng.ExtractionReport("o1")
	if err != nil {
		t.Fatal(err)
	}
	if !ext.Ambiguous || ext.Source.ExtractorVersion == "" {
		t.Fatalf("extraction report missing details: %+v", ext)
	}
}

func TestInterpretationFlowsIntoView(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("o1", domain.KindObligation, "reasonable efforts", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AddInterpretation("o1", "counsel", "reasonable means within 5 business days"); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if view.Interpretation != "reasonable means within 5 business days" {
		t.Fatalf("interpretation missing from view: %q", view.Interpretation)
	}
	history := eng.Interpretations("o1")
	if len(history) != 1 {
		t.Fatalf("expected one interpretation, got %d", len(history))
	}
}

func TestSnapshotRollbackAndPersistence(t *testing.T) {
	eng, st, _ := newTestEngine(t)
	if _, _, err := eng.AddClause(clauseInput("o1", domain.KindObligation, "first version", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	snap, err := eng.CreateSnapshot("baseline")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := eng.UpdateClause("o1", clauseInput("o1", domain.KindObligation, "second version", 1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	view, _ := eng.ObligationView("o1")
	if view.Text != "second version" || view.Version != 2 {
		t.Fatalf("precondition failed: %+v", view)
	}

	safety, _, err := eng.Rollback(snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if safety.Label == "" {
		t.Fatal("rollback must create an auto safety snapshot")
	}
	view, _ = eng.ObligationView("o1")
	if view.Text != "first version" || view.Version != 1 {
		t.Fatalf("rollback failed, got version %d text %q", view.Version, view.Text)
	}

	// A fresh engine over the same JSON files sees the rolled-back state.
	reloaded, err := New(st)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.FullRecompute()
	view, err = reloaded.ObligationView("o1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Text != "first version" {
		t.Fatalf("persistence reload failed: %q", view.Text)
	}
	snaps := reloaded.ListSnapshots()
	if len(snaps) < 2 {
		t.Fatalf("expected baseline plus safety snapshot, got %d", len(snaps))
	}
}

func TestRollbackUnknownSnapshot(t *testing.T) {
	eng, _, _ := newTestEngine(t)
	if _, _, err := eng.Rollback("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
