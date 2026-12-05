package reconcile

import (
	"context"
	"testing"
	"time"

	"reconcile/internal/domain"
	"reconcile/internal/external"
)

func TestExternalFailureRaisesVersionedConflictAndCompensation(t *testing.T) {
	svc, mock := newTestService(t, external.Config{})
	ctx := context.Background()

	result, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-4", IdempotencyKey: "idem-4", Version: "v1",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	// 外部处理失败并回包，对账应产生冲突而非自行改写终态。
	mock.MarkFailed("req-4", "idem-4")
	if err := svc.HandleCallback(ctx, domain.CallbackEvent{
		RequestID: "req-4", IdempotencyKey: "idem-4",
		Run: 1, Status: domain.ExtFailed, DeliveredAt: svc.now(),
	}); err != nil {
		t.Fatalf("callback: %v", err)
	}

	task, err := svc.GetTask(result.Task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.StatusConflict || task.ConflictID == "" {
		t.Fatalf("expected conflict state, got %+v", task)
	}

	conflicts, err := svc.ListConflicts("v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts["v1"]) != 1 || conflicts["v1"][0].ConflictType != domain.ConflictDiverged {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}

	// 人工裁决：执行补偿。
	resolved, err := svc.Decide(ctx, DecisionRequest{
		ConflictID: task.ConflictID,
		Decision:   domain.DecisionCompensate,
		Operator:   "alice",
		Note:       "rollback external charge",
	})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if !resolved.Reconciled || resolved.Status != domain.StatusReconciled {
		t.Fatalf("expected reconciled after compensation, got %+v", resolved)
	}

	comps, err := svc.ListCompensations("v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(comps["v1"]) != 1 || comps["v1"][0].Result != domain.CompDone {
		t.Fatalf("unexpected compensations: %+v", comps)
	}

	// 裁决结论必须回写到冲突记录。
	conflicts, _ = svc.ListConflicts("v1")
	if conflicts["v1"][0].Decision != domain.DecisionCompensate ||
		conflicts["v1"][0].DecidedBy != "alice" {
		t.Fatalf("decision not persisted: %+v", conflicts["v1"][0])
	}
}

func TestReplayRemoteStartsNewRunNumber(t *testing.T) {
	svc, mock := newTestService(t, external.Config{CallbackDelay: time.Hour})
	ctx := context.Background()

	result, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-5", IdempotencyKey: "idem-5", Version: "v2",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	mock.MarkFailed("req-5", "idem-5")
	if err := svc.HandleCallback(ctx, domain.CallbackEvent{
		RequestID: "req-5", IdempotencyKey: "idem-5",
		Run: 1, Status: domain.ExtFailed, DeliveredAt: svc.now(),
	}); err != nil {
		t.Fatal(err)
	}
	task, _ := svc.GetTask(result.Task.TaskID)

	replayed, err := svc.Decide(ctx, DecisionRequest{
		ConflictID: task.ConflictID,
		Decision:   domain.DecisionReplayRemote,
		Operator:   "bob",
	})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if replayed.CurrentRun != 2 || replayed.Status != domain.StatusPending {
		t.Fatalf("expected new run 2 in pending, got %+v", replayed)
	}
	if replayed.ConflictID != "" {
		t.Fatalf("conflict id should be cleared, got %s", replayed.ConflictID)
	}

	// 重放后的任务在新回包到达前处于 PENDING；此时主动对账不得重复登记冲突。
	report, err := svc.Reconcile(ctx, replayed.TaskID)
	if err != nil {
		t.Fatalf("reconcile after replay: %v", err)
	}
	if report.Result == domain.ReconConflict {
		t.Fatalf("reconcile must not re-raise a conflict for a replayed task: %+v", report)
	}
	conflicts, err := svc.ListConflicts("v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts["v2"]) != 1 {
		t.Fatalf("expected only the original conflict record, got %d", len(conflicts["v2"]))
	}
}
