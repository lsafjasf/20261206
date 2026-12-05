package external

import (
	"context"
	"sync"
	"testing"
	"time"

	"reconcile/internal/domain"
)

func TestMockDeliversDelayedDuplicateCallbacksWithRunNumber(t *testing.T) {
	var mu sync.Mutex
	var got []domain.CallbackEvent
	mock := NewMockService(Config{
		CallbackDelay:  20 * time.Millisecond,
		DuplicateDelay: 10 * time.Millisecond,
		DuplicateCount: 2,
	}, func(event domain.CallbackEvent) {
		mu.Lock()
		got = append(got, event)
		mu.Unlock()
	})

	ctx := context.Background()
	status, err := mock.Submit(ctx, "req-9", "idem-9", 1)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if status != domain.ExtPending {
		t.Fatalf("expected pending right after submit, got %s", status)
	}

	// 重复提交同一幂等键返回既有记录，不安排新的回包副作用。
	if _, err := mock.Submit(ctx, "req-9", "idem-9", 1); err != nil {
		t.Fatalf("idempotent resubmit: %v", err)
	}

	deadline := time.After(2 * time.Second)
	for {
		mu.Lock()
		count := len(got)
		mu.Unlock()
		if count == 3 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("expected 3 callbacks (1 original + 2 duplicates), got %d", count)
		case <-time.After(5 * time.Millisecond):
		}
	}

	events := mock.Events("req-9", "idem-9")
	if len(events) != 3 {
		t.Fatalf("mock should retain all 3 callback events, got %d", len(events))
	}
	for _, event := range events {
		if event.Run != 1 || event.Status != domain.ExtSuccess {
			t.Fatalf("callback lost run/status identity: %+v", event)
		}
	}

	rec, err := mock.Query(ctx, "req-9", "idem-9")
	if err != nil {
		t.Fatal(err)
	}
	if rec.CallbackCount != 3 || rec.Run != 1 {
		t.Fatalf("unexpected external record: %+v", rec)
	}
}

func TestMockSubmitFailure(t *testing.T) {
	mock := NewMockService(Config{SubmitFailRun: 1}, nil)
	if _, err := mock.Submit(context.Background(), "req-10", "idem-10", 1); err != ErrSubmitFailed {
		t.Fatalf("expected ErrSubmitFailed, got %v", err)
	}
	if _, err := mock.Query(context.Background(), "req-10", "idem-10"); err != ErrNotFound {
		t.Fatalf("expected no record after failed submit, got %v", err)
	}
}
