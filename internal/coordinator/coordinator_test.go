package coordinator

import (
	"errors"
	"testing"
	"time"
)

func newTestEngine(t *testing.T) (*Engine, *FakeClock) {
	t.Helper()
	clock := NewFakeClock(time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC))
	store, err := NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewWithClock(store, clock), clock
}

func register(t *testing.T, e *Engine, id string) {
	t.Helper()
	_, err := e.RegisterTask(id, Caller{Service: "svc", Instance: "pod", Request: "req-" + id}, "")
	if err != nil {
		t.Fatal(err)
	}
}

func TestAcquireBlocksAndDetectsDeadlock(t *testing.T) {
	e, _ := newTestEngine(t)
	register(t, e, "a")
	register(t, e, "b")

	if err := e.AcquireLease("a", "l1", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("b", "l2", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("a", "l2", "a waits b", 0, 0); err != nil {
		t.Fatal(err)
	}
	err := e.AcquireLease("b", "l1", "b waits a", 0, 0)
	var deadlock *DeadlockError
	if !errors.As(err, &deadlock) {
		t.Fatalf("expected DeadlockError, got %v", err)
	}

	report := e.Analyze()
	if !report.Deadlocked {
		t.Fatal("wait graph must retain the cycle")
	}
	if len(deadlock.Path) != 3 || deadlock.Path[0] != deadlock.Path[2] {
		t.Fatalf("cycle path not closed: %v", deadlock.Path)
	}
}

func TestCancelReleasesDownstreamWaiter(t *testing.T) {
	e, _ := newTestEngine(t)
	register(t, e, "holder")
	register(t, e, "waiter")

	if err := e.AcquireLease("holder", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("waiter", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}

	res, err := e.CancelTask("holder", "operator cancel")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Released) != 1 || res.Released[0] != "row" {
		t.Fatalf("released = %v", res.Released)
	}
	if len(res.WakeUps) != 1 || res.WakeUps[0] != "waiter" {
		t.Fatalf("woken = %v, want waiter", res.WakeUps)
	}
	waiter, _ := e.Task("waiter")
	if waiter.Status != StatusRunning {
		t.Fatalf("waiter status = %s", waiter.Status)
	}
	if len(waiter.HeldLeases) != 1 || waiter.HeldLeases[0] != "row" {
		t.Fatalf("waiter leases = %v", waiter.HeldLeases)
	}
}

func TestResumeOnlyFromSafeCheckpoint(t *testing.T) {
	e, _ := newTestEngine(t)
	register(t, e, "t")

	unsafe, err := e.AddCheckpoint("t", false, "mid write")
	if err != nil {
		t.Fatal(err)
	}
	safe, err := e.AddCheckpoint("t", true, "committed")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.Resume("t", unsafe.ID, ""); !errors.Is(err, ErrIllegalResume) {
		t.Fatalf("unsafe resume err = %v, want ErrIllegalResume", err)
	}
	task, err := e.Resume("t", safe.ID, "recover")
	if err != nil {
		t.Fatalf("safe resume: %v", err)
	}
	if task.Status != StatusRunning || task.LastCheckpointID != safe.ID {
		t.Fatalf("resumed task = %+v", task)
	}
}

func TestWaitTimeoutReleasesAndFails(t *testing.T) {
	e, clock := newTestEngine(t)
	register(t, e, "h")
	register(t, e, "w")

	if err := e.AcquireLease("h", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("w", "side", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("w", "row", "", 0, 3*time.Second); err != nil {
		t.Fatal(err)
	}

	clock.Advance(2 * time.Second)
	if res, _ := e.ProcessTimeouts(); len(res) != 0 {
		t.Fatalf("timeout fired early: %+v", res)
	}
	clock.Advance(2 * time.Second)
	res, err := e.ProcessTimeouts()
	if err != nil || len(res) != 1 {
		t.Fatalf("timeouts = %d err = %v", len(res), err)
	}
	w, _ := e.Task("w")
	if w.Status != StatusFailed || len(w.HeldLeases) != 0 {
		t.Fatalf("w after timeout = %+v", w)
	}
	again, _ := e.ProcessTimeouts()
	if len(again) != 0 {
		t.Fatalf("timeout processed twice: %+v", again)
	}
}

func TestLeaseExpirationWakesWaiter(t *testing.T) {
	e, clock := newTestEngine(t)
	register(t, e, "h")
	register(t, e, "w")

	if err := e.AcquireLease("h", "row", "", 2*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("w", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}

	clock.Advance(3 * time.Second)
	res, err := e.ExpireLeases()
	if err != nil || len(res) != 1 {
		t.Fatalf("expirations = %+v err = %v", res, err)
	}
	if res[0].Kind != "expire" || len(res[0].WakeUps) != 1 {
		t.Fatalf("expire resolution = %+v", res[0])
	}
	w, _ := e.Task("w")
	if len(w.HeldLeases) != 1 || w.Status != StatusRunning {
		t.Fatalf("waiter after expiry = %+v", w)
	}
	h, _ := e.Task("h")
	if len(h.HeldLeases) != 0 {
		t.Fatalf("holder retained expired lease: %v", h.HeldLeases)
	}
}

func TestCancelWaitingTaskClearsBlock(t *testing.T) {
	e, _ := newTestEngine(t)
	register(t, e, "holder")
	register(t, e, "w")

	if err := e.AcquireLease("holder", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.AcquireLease("w", "row", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	res, err := e.CancelTask("w", "give up waiting")
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "cancel" {
		t.Fatalf("kind = %s", res.Kind)
	}
	if len(e.Blocks()) != 0 {
		t.Fatalf("blocks = %v, want empty", e.Blocks())
	}
	w, _ := e.Task("w")
	if w.Status != StatusCancelled || w.WaitingFor != "" {
		t.Fatalf("w = %+v", w)
	}
	holder, _ := e.Task("holder")
	if len(holder.HeldLeases) != 1 {
		t.Fatalf("holder lost its lease: %v", holder.HeldLeases)
	}
}
