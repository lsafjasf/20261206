package store

import (
	"testing"
	"time"

	"alertmerge/internal/domain"
)

func TestFlushAndReadBatches(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	st, err := New(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}

	first, err := st.Flush(Pending{
		Notifications: []domain.NotificationRecord{{CaseID: "case-1", TaskID: "task-1", Channel: "chat"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.Flush(Pending{
		Owners:   []domain.OwnerRecord{{CaseID: "case-1", Owner: "alice"}},
		Closures: []domain.ClosureRecord{{CaseID: "case-1", TaskID: "task-1", Result: "closed"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("batch ids must be unique: %s", first)
	}

	batches, err := st.ReadBatches()
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 {
		t.Fatalf("expected 2 batch files, got %d", len(batches))
	}
	if batches[0].ID != first || batches[1].ID != second {
		t.Fatalf("batch order wrong: %s then %s", batches[0].ID, batches[1].ID)
	}
	if got := batches[0].Notifications[0].TaskID; got != "task-1" {
		t.Fatalf("notification round trip wrong: %s", got)
	}
	if batches[0].Notifications[0].BatchID != first || batches[0].Notifications[0].ID == "" {
		t.Fatal("store should stamp batch id and record id")
	}
	if len(batches[0].Owners) != 0 || len(batches[0].Closures) != 0 {
		t.Fatal("empty record slices should be persisted as empty arrays")
	}
}
