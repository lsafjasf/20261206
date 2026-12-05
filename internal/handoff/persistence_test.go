package handoff

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotsAndEventLogPersistAndReload(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")

	root := f.store.root
	for _, p := range []string{
		filepath.Join(root, "tasks", "task1.json"),
		filepath.Join(root, "handoffs", pkg.ID+".json"),
		filepath.Join(root, "events", "task1.jsonl"),
	} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("expected snapshot file %s: %v", p, err)
		}
		if info.Size() == 0 {
			t.Fatalf("snapshot file %s is empty", p)
		}
	}

	// Reopen the same directory: cache must hydrate from disk.
	reloaded, err := NewFileStore(root)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	task, err := reloaded.GetTask(f.ctx, "task1")
	if err != nil {
		t.Fatalf("reloaded task: %v", err)
	}
	if task.State != StateHandingOff || task.ActiveLease == nil ||
		task.ActiveLease.Token != pkg.Lease.Token {
		t.Fatalf("reloaded task lost lease/state: %+v", task)
	}
	pkg2, err := reloaded.GetHandoff(f.ctx, pkg.ID)
	if err != nil || pkg2.Snapshot.MemoryRefs[0].Digest != "deadbeef" {
		t.Fatalf("reloaded handoff snapshot wrong: %v", err)
	}
	events, err := reloaded.Events(f.ctx, "task1")
	if err != nil {
		t.Fatalf("reloaded events: %v", err)
	}
	if len(events) < 3 {
		t.Fatalf("event log too short: %d", len(events))
	}
	// Sequence numbers must be monotonic with no gaps after reload.
	for i, ev := range events {
		if ev.Seq != int64(i+1) {
			t.Fatalf("event seq gap at %d: %d", i, ev.Seq)
		}
	}
}

func TestTraceReportsPermissionsAndUnfinished(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")

	view, err := f.svc.Trace(f.ctx, "task1", &newExec)
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	if view.Permissions == nil || !view.Permissions.CanAccept || !view.Permissions.LeaseValid {
		t.Fatalf("receiver permissions wrong: %+v", view.Permissions)
	}
	if len(view.Unfinished) != 3 || len(view.Handoffs) != 1 {
		t.Fatalf("trace view incomplete: %+v", view)
	}
	if view.Handoffs[0].ID != pkg.ID {
		t.Fatalf("trace handoff mismatch")
	}

	// An unrelated executor has no rights.
	otherView, err := f.svc.Trace(f.ctx, "task1", &other)
	if err != nil {
		t.Fatalf("trace other: %v", err)
	}
	if otherView.Permissions.CanAccept || otherView.Permissions.LeaseValid {
		t.Fatalf("other executor must not have rights: %+v", otherView.Permissions)
	}

	// After lease expiry the trace reflects the loss of rights.
	f.clock.Advance(2 * time.Minute)
	expired, _ := f.svc.Trace(f.ctx, "task1", &newExec)
	if expired.Permissions.CanAccept || expired.Permissions.LeaseValid {
		t.Fatalf("expired lease should remove rights: %+v", expired.Permissions)
	}
}
