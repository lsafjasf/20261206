package reconcile

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"reconcile/internal/domain"
	"reconcile/internal/external"
	"reconcile/internal/recjournal"
	"reconcile/internal/store"
)

func newTestService(t *testing.T, cfg external.Config) (*Service, *external.MockService) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	st := store.New(dir)
	if err := st.Load(); err != nil {
		t.Fatalf("load store: %v", err)
	}

	var callbacks []domain.CallbackEvent
	var mu sync.Mutex
	mock := external.NewMockService(cfg, func(event domain.CallbackEvent) {
		mu.Lock()
		callbacks = append(callbacks, event)
		mu.Unlock()
	})

	seq := 0
	idGen := func(prefix string) string {
		seq++
		return prefix + "-" + string(rune('a'+seq-1))
	}
	conflictJournal := recjournal.New[domain.ConflictRecord](filepath.Join(dir, "journal"))
	compJournal := recjournal.New[domain.CompensationRecord](filepath.Join(dir, "journal"))
	svc := NewService(st, mock, conflictJournal, compJournal, idGen)
	svc.now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC) }

	t.Cleanup(func() {
		mu.Lock()
		t.Logf("mock delivered %d callbacks", len(callbacks))
		mu.Unlock()
	})
	return svc, mock
}

func TestSubmitBlocksDuplicateBeforeReconciliation(t *testing.T) {
	svc, mock := newTestService(t, external.Config{CallbackDelay: time.Hour})
	ctx := context.Background()

	first, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-1", IdempotencyKey: "idem-1", Version: "v1",
	})
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}

	_, err = svc.Submit(ctx, SubmitRequest{
		RequestID: "req-1", IdempotencyKey: "idem-1", Version: "v1",
	})
	if !errors.Is(err, ErrDuplicateSubmission) {
		t.Fatalf("expected ErrDuplicateSubmission, got %v", err)
	}

	// 强制对账成功后，同样的幂等键允许幂等回放，且不重复提交外部系统。
	mock.MarkSuccess("req-1", "idem-1")
	if _, err := svc.Reconcile(ctx, first.Task.TaskID); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	replay, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-1", IdempotencyKey: "idem-1", Version: "v1",
	})
	if err != nil {
		t.Fatalf("replay submit: %v", err)
	}
	if !replay.Replay || !replay.Task.Reconciled {
		t.Fatalf("expected reconciled replay, got %+v", replay)
	}
}

func TestDuplicateCallbacksRetainSnapshotsAndBackfillOnly(t *testing.T) {
	svc, mock := newTestService(t, external.Config{
		CallbackDelay:  10 * time.Millisecond,
		DuplicateDelay: 5 * time.Millisecond,
		DuplicateCount: 2, // 首次 + 2 次重复
	})
	ctx := context.Background()

	result, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-2", IdempotencyKey: "idem-2", Version: "v2",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	// 直接以同步方式模拟 mock 的三次回包（含重复回包）。
	for i := 0; i < 3; i++ {
		if err := svc.HandleCallback(ctx, domain.CallbackEvent{
			RequestID:      "req-2",
			IdempotencyKey: "idem-2",
			Run:            1,
			Status:         domain.ExtSuccess,
			DeliveredAt:    svc.now(),
		}); err != nil {
			t.Fatalf("callback %d: %v", i, err)
		}
	}

	task, err := svc.GetTask(result.Task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if !task.Reconciled || task.Status != domain.StatusReconciled {
		t.Fatalf("expected reconciled task, got status=%s reconciled=%v", task.Status, task.Reconciled)
	}

	// 三次回包都要保留在历史快照里，且运行编号保持为 1。
	callbackSnapshots := 0
	for _, snap := range task.Snapshots {
		if snap.Run != 1 {
			t.Fatalf("snapshot run changed unexpectedly: %+v", snap)
		}
		if len(snap.Note) >= 8 && snap.Note[:8] == "callback" {
			callbackSnapshots++
		}
	}
	if callbackSnapshots != 3 {
		t.Fatalf("expected 3 callback snapshots, got %d", callbackSnapshots)
	}

	// 重复回包的投递侧行为由 external 包的独立测试覆盖。
	_ = mock
}

func TestExternalSuccessLocalFailureBackfillsStateOnly(t *testing.T) {
	svc, mock := newTestService(t, external.Config{})
	ctx := context.Background()

	result, err := svc.Submit(ctx, SubmitRequest{
		RequestID: "req-3", IdempotencyKey: "idem-3", Version: "v1",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	// 模拟智能体恢复场景：外部已成功，但本地任务仍停留在 PENDING。
	mock.MarkSuccess("req-3", "idem-3")
	before, _ := svc.LookupExternal("req-3", "idem-3")

	report, err := svc.Reconcile(ctx, result.Task.TaskID)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Result != domain.ReconBackfilled || !report.Reconciled {
		t.Fatalf("expected backfilled reconciled report, got %+v", report)
	}

	after, err := svc.LookupExternal("req-3", "idem-3")
	if err != nil {
		t.Fatal(err)
	}
	// 只补写本地状态，外部记录不得被重新提交或改写运行编号。
	if after.Run != before.Run {
		t.Fatalf("external run was mutated: before=%+v after=%+v", before, after)
	}
}
