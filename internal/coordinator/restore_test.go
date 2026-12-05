package coordinator

import (
	"testing"
	"time"
)

func clockTime() time.Time {
	return time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
}

func TestRestoreMarksInFlightInterrupted(t *testing.T) {
	store, err := NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := NewFakeClock(clockTime())
	engine := NewWithClock(store, clock)

	if _, err := engine.RegisterTask("t", Caller{Service: "svc", Request: "req-t"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := engine.AcquireLease("t", "l", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	safe, err := engine.AddCheckpoint("t", true, "safe point")
	if err != nil {
		t.Fatal(err)
	}
	before := engine.Version()

	rebuilt := NewWithClock(store, clock)
	snap, err := rebuilt.Restore()
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if snap == nil || snap.Version <= before {
		t.Fatalf("restore snapshot version = %+v, want > %d", snap, before)
	}

	task, err := rebuilt.Task("t")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != StatusInterrupted {
		t.Fatalf("restored status = %s, want interrupted", task.Status)
	}
	if task.Caller.Request != "req-t" {
		t.Fatalf("caller not restored: %+v", task.Caller)
	}
	if _, err := rebuilt.Resume("t", safe.ID, "resume after restart"); err != nil {
		t.Fatalf("resume after restore: %v", err)
	}
	task, _ = rebuilt.Task("t")
	if task.Status != StatusRunning {
		t.Fatalf("post-restore resume status = %s", task.Status)
	}
}

func TestEveryMutationBumpsPersistedVersion(t *testing.T) {
	store, err := NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine := New(store)

	if _, err := engine.RegisterTask("t", Caller{Service: "s"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := engine.AcquireLease("t", "l", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.AddCheckpoint("t", true, "cp"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.CancelTask("t", "done"); err != nil {
		t.Fatal(err)
	}

	if engine.Version() != 4 {
		t.Fatalf("version = %d, want 4", engine.Version())
	}
	for v := 1; v <= 4; v++ {
		snap, err := store.LoadVersion(v)
		if err != nil {
			t.Fatalf("missing snapshot v%d: %v", v, err)
		}
		if snap.Version != v {
			t.Fatalf("snapshot file v%d reports version %d", v, snap.Version)
		}
	}
	latest, err := store.Load()
	if err != nil || latest.Version != 4 {
		t.Fatalf("latest = %+v err=%v", latest, err)
	}
}
