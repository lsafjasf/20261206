package handoff

import (
	"errors"
	"testing"
	"time"
)

func TestDeliveryFailureThenRetrySucceeds(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")

	boom := errors.New("inbox unavailable")
	f.transport.FailNext(1, boom)

	pkg, err := f.svc.InitiateHandoff(f.ctx, InitiateHandoffInput{
		TaskID: "task1", From: oldExec, To: newExec,
	})
	if err != nil {
		t.Fatalf("initiate should surface package even on delivery failure: %v", err)
	}
	if pkg.Status != "failed" || pkg.LastError != boom.Error() {
		t.Fatalf("status = %s err = %q, want failed with transport error",
			pkg.Status, pkg.LastError)
	}
	// Old executor stays locked out even while delivery failed.
	if _, err := f.svc.UpdateDraft(f.ctx, UpdateDraftInput{
		TaskID: "task1", Actor: oldExec, DraftID: "d1", Title: "x", Content: "y",
	}); CodeOf(err) != CodeStaleExecutor {
		t.Fatalf("old executor write after failed delivery err = %v", err)
	}

	retried, err := f.svc.RetryHandoff(f.ctx, pkg.ID, oldExec)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Status != "delivered" || retried.Attempt != 2 {
		t.Fatalf("retry result = %+v, want delivered attempt 2", retried)
	}
	if f.transport.DeliveryCount(pkg.ID) != 1 {
		t.Fatalf("successful deliveries = %d, want 1",
			f.transport.DeliveryCount(pkg.ID))
	}

	accepted, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if accepted.Status != "accepted" {
		t.Fatalf("status = %s, want accepted", accepted.Status)
	}

	// Retrying an accepted package must be rejected.
	if _, err := f.svc.RetryHandoff(f.ctx, pkg.ID, oldExec); CodeOf(err) != CodeHandoffNotActive {
		t.Fatalf("retry accepted err = %v, want handoff_not_active", err)
	}
}

func TestDuplicateReceiveIsIdempotent(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")

	first, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec)
	if err != nil {
		t.Fatalf("first accept: %v", err)
	}
	firstAcceptedAt := first.AcceptedAt

	second, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec)
	if err != nil {
		t.Fatalf("duplicate accept must not error: %v", err)
	}
	if second.Status != "accepted" ||
		!second.AcceptedAt.Equal(*firstAcceptedAt) {
		t.Fatalf("duplicate accept changed state: %+v", second)
	}

	// A different executor cannot accept the same package.
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, other); CodeOf(err) != CodeWrongReceiver {
		t.Fatalf("wrong receiver accept err = %v, want wrong_receiver", err)
	}

	events, _ := f.store.Events(f.ctx, "task1")
	acceptedEvents := 0
	for _, ev := range events {
		if ev.Type == EvHandoffAccepted {
			acceptedEvents++
		}
	}
	if acceptedEvents != 2 {
		t.Fatalf("accept events = %d, want 2 (one idempotent replay)", acceptedEvents)
	}
}

func TestSecondHandoffBlockedWhileInFlight(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	initiate(t, f, "task1")

	_, err := f.svc.InitiateHandoff(f.ctx, InitiateHandoffInput{
		TaskID: "task1", From: oldExec, To: other,
	})
	if CodeOf(err) != CodeHandoffInFlight {
		t.Fatalf("second handoff err = %v, want handoff_in_flight", err)
	}
}
