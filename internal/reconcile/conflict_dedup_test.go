package reconcile

import (
	"context"
	"testing"

	"reconcile/internal/domain"
	"reconcile/internal/external"
)

func TestRepeatedFailureCallbacksRaiseSingleConflict(t *testing.T) {
	svc, mock := newTestService(t, external.Config{})
	ctx := context.Background()

	result, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-6", IdempotencyKey: "idem-6", Version: "v1",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	mock.MarkFailed("req-6", "idem-6")

	for i := 0; i < 3; i++ {
		if err := svc.HandleCallback(ctx, domain.CallbackEvent{
			RequestID: "req-6", IdempotencyKey: "idem-6",
			Run: 1, Status: domain.ExtFailed, DeliveredAt: svc.now(),
		}); err != nil {
			t.Fatalf("callback %d: %v", i, err)
		}
	}

	conflicts, err := svc.ListConflicts("v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts["v1"]) != 1 {
		t.Fatalf("expected exactly one conflict record, got %d", len(conflicts["v1"]))
	}

	task, err := svc.GetTask(result.Task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.StatusConflict {
		t.Fatalf("expected conflict state, got %s", task.Status)
	}
	// 三次回包仍全部保留为快照。
	callbackSnapshots := 0
	for _, snap := range task.Snapshots {
		if len(snap.Note) >= 8 && snap.Note[:8] == "callback" {
			callbackSnapshots++
		}
	}
	if callbackSnapshots != 3 {
		t.Fatalf("expected 3 callback snapshots retained, got %d", callbackSnapshots)
	}
}
