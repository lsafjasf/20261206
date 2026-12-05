package handoff

import (
	"testing"
	"time"
)

func initiate(t *testing.T, f *fixture, id string) *HandoffPackage {
	t.Helper()
	pkg, err := f.svc.InitiateHandoff(f.ctx, InitiateHandoffInput{
		TaskID: id, From: oldExec, To: newExec,
	})
	if err != nil {
		t.Fatalf("initiate: %v", err)
	}
	return pkg
}

func TestOldExecutorWritesAreRejected(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	initiate(t, f, "task1")

	_, err := f.svc.UpdateDraft(f.ctx, UpdateDraftInput{
		TaskID: "task1", Actor: oldExec, DraftID: "d1", Title: "x", Content: "y",
	})
	if CodeOf(err) != CodeStaleExecutor {
		t.Fatalf("old executor write err = %v, want stale_executor", err)
	}

	_, err = f.svc.AddAttachment(f.ctx, "task1", oldExec,
		Attachment{ID: "a2", URI: "s3://x/a2"})
	if CodeOf(err) != CodeStaleExecutor {
		t.Fatalf("old executor attachment err = %v, want stale_executor", err)
	}

	_, err = f.svc.DecideApproval(f.ctx, "task1", oldExec, "ap1", "approved")
	if CodeOf(err) != CodeStaleExecutor {
		t.Fatalf("old executor approval err = %v, want stale_executor", err)
	}

	// The rejection must be traceable in the event log.
	events, err := f.store.Events(f.ctx, "task1")
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	rejections := 0
	for _, ev := range events {
		if ev.Type == EvWriteRejected {
			rejections++
		}
	}
	if rejections != 3 {
		t.Fatalf("rejection events = %d, want 3", rejections)
	}
}

func TestReceiverWritesNeedValidLeaseAndExpire(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")

	// Receiver can write while handing_off and lease is valid.
	if _, err := f.svc.UpdateDraft(f.ctx, UpdateDraftInput{
		TaskID: "task1", Actor: newExec, DraftID: "d1", Title: "p2", Content: "v2",
	}); err != nil {
		t.Fatalf("receiver write: %v", err)
	}

	// Advance past lease expiry: receiver writes now fail with lease_expired.
	f.clock.Advance(2 * time.Minute)
	_, err := f.svc.UpdateDraft(f.ctx, UpdateDraftInput{
		TaskID: "task1", Actor: newExec, DraftID: "d1", Title: "p3", Content: "v3",
	})
	if CodeOf(err) != CodeLeaseExpired {
		t.Fatalf("expired receiver write err = %v, want lease_expired", err)
	}

	// Acceptance after expiry is also refused.
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec); CodeOf(err) != CodeLeaseExpired {
		t.Fatalf("late accept err = %v, want lease_expired", err)
	}

	// Renewal then acceptance succeeds again.
	if _, err := f.svc.RenewLease(f.ctx, pkg.ID, newExec); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec); err != nil {
		t.Fatalf("accept after renew: %v", err)
	}
	task, _ := f.svc.GetTask(f.ctx, "task1")
	if task.State != StateHandoffDone || task.Owner.ID != newExec.ID {
		t.Fatalf("ownership transfer failed: %+v", task.Owner)
	}
}

func TestSnapshotStaysFrozenAfterLaterMutation(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")

	// Receiver mutates live task state after the snapshot was taken.
	if _, err := f.svc.UpdateDraft(f.ctx, UpdateDraftInput{
		TaskID: "task1", Actor: newExec, DraftID: "d1", Title: "changed", Content: "changed",
	}); err != nil {
		t.Fatalf("receiver write: %v", err)
	}
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec); err != nil {
		t.Fatalf("accept: %v", err)
	}

	fromDisk, err := f.store.GetHandoff(f.ctx, pkg.ID)
	if err != nil {
		t.Fatalf("get handoff: %v", err)
	}
	if fromDisk.Drafts[0].Content != "v1" {
		t.Fatalf("snapshot draft mutated: %+v", fromDisk.Drafts[0])
	}
	if fromDisk.Snapshot.Goals[0].Description != "finish migration" {
		t.Fatalf("snapshot goals mutated")
	}
	if fromDisk.Status != "accepted" {
		t.Fatalf("status = %s, want accepted", fromDisk.Status)
	}
}
