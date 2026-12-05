package merger

import (
	"testing"
	"time"

	"alertmerge/internal/domain"
)

func fixedClock() time.Time {
	return time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
}

func sampleAlert(id, task string) domain.Alert {
	return domain.Alert{
		AlertID:     id,
		RootRequest: "root-77",
		Stage:       "payment",
		Idempotency: "idem-9",
		TaskID:      task,
		Resource:    "res-" + task,
		Message:     "failure",
		OccurredAt:  fixedClock(),
	}
}

func TestIngestMergesDuplicatesButKeepsTasksSeparate(t *testing.T) {
	registry := New(func() time.Time { return fixedClock() })

	first, caseCreated, taskCreated := registry.Ingest(sampleAlert("al-1", "task-1"))
	if !caseCreated || !taskCreated {
		t.Fatalf("first ingest should create case and task, got %v/%v", caseCreated, taskCreated)
	}

	second, caseCreated, taskCreated := registry.Ingest(sampleAlert("al-2", "task-1"))
	if caseCreated || taskCreated {
		t.Fatalf("duplicate alert must not create case or task, got %v/%v", caseCreated, taskCreated)
	}
	if second.ID != first.ID {
		t.Fatalf("duplicate alert merged into different case: %s vs %s", second.ID, first.ID)
	}

	third, _, taskCreated := registry.Ingest(sampleAlert("al-3", "task-2"))
	if !taskCreated {
		t.Fatal("different task under same key must be recorded separately")
	}
	if len(third.Tasks) != 2 {
		t.Fatalf("expected 2 affected tasks, got %d", len(third.Tasks))
	}
	if third.AlertCount != 3 {
		t.Fatalf("expected 3 merged alerts, got %d", third.AlertCount)
	}
	if third.Tasks["task-1"].AlertCount != 2 || third.Tasks["task-2"].AlertCount != 1 {
		t.Fatalf("per-task alert counts wrong: %+v", third.Tasks)
	}
	if len(third.Evidence) != 3 {
		t.Fatalf("each alert contributes shared evidence, got %d", len(third.Evidence))
	}
}

func TestDifferentKeysProduceDifferentCases(t *testing.T) {
	registry := New(func() time.Time { return fixedClock() })
	alertA := sampleAlert("al-1", "task-1")
	alertB := sampleAlert("al-2", "task-1")
	alertB.Idempotency = "other"

	registry.Ingest(alertA)
	registry.Ingest(alertB)

	if len(registry.List()) != 2 {
		t.Fatalf("different idempotency keys must produce different cases, got %d", len(registry.List()))
	}
}

func TestSnapshotsAreCopies(t *testing.T) {
	registry := New(func() time.Time { return fixedClock() })
	snapshot, _, _ := registry.Ingest(sampleAlert("al-1", "task-1"))
	snapshot.Tasks["task-1"].Status = domain.TaskClosed

	again, ok := registry.Get(snapshot.ID)
	if !ok {
		t.Fatal("case missing")
	}
	if again.Tasks["task-1"].Status != domain.TaskOpen {
		t.Fatal("mutating a snapshot must not change registry state")
	}
}

func TestConcurrentIngestMergesIntoOneCase(t *testing.T) {
	registry := New(func() time.Time { return fixedClock() })
	done := make(chan struct{})
	for i := 0; i < 20; i++ {
		go func(i int) {
			registry.Ingest(sampleAlert("al", "task-shared"))
			done <- struct{}{}
		}(i)
	}
	for i := 0; i < 20; i++ {
		<-done
	}
	cases := registry.List()
	if len(cases) != 1 {
		t.Fatalf("expected one merged case, got %d", len(cases))
	}
	if cases[0].AlertCount != 20 || cases[0].Tasks["task-shared"].AlertCount != 20 {
		t.Fatalf("concurrent counts wrong: %+v", cases[0])
	}
}
