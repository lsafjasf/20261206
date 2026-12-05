package handoff

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSideEffectRunsOnceAndReplays(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec); err != nil {
		t.Fatalf("accept: %v", err)
	}

	first, err := f.svc.ExecuteSideEffect(f.ctx, "task1", "notify", "email-1", newExec)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if first.Replayed || first.Result != "notified:email-1" {
		t.Fatalf("first run = %+v", first)
	}

	second, err := f.svc.ExecuteSideEffect(f.ctx, "task1", "notify", "email-1", newExec)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !second.Replayed || second.Result != first.Result {
		t.Fatalf("second call should replay identical result: %+v", second)
	}

	task, _ := f.svc.GetTask(f.ctx, "task1")
	if len(task.SideEffects) != 1 {
		t.Fatalf("persisted runs = %d, want 1", len(task.SideEffects))
	}
}

func TestConcurrentSameSideEffectIsBlocked(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	pkg := initiate(t, f, "task1")
	if _, err := f.svc.AcceptHandoff(f.ctx, pkg.ID, newExec); err != nil {
		t.Fatalf("accept: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var runs int32
	var enterOnce sync.Once
	f.svc.RegisterSideEffect("slow", func(ctx context.Context, key string) (string, error) {
		atomic.AddInt32(&runs, 1)
		enterOnce.Do(func() { close(entered) })
		<-release
		return "done", nil
	})

	var firstWG, secondWG sync.WaitGroup
	firstWG.Add(1)
	var firstErr, secondErr error
	var firstResult *SideEffectResult
	go func() {
		defer firstWG.Done()
		firstResult, firstErr = f.svc.ExecuteSideEffect(f.ctx, "task1", "slow", "job-9", newExec)
	}()

	// Wait until the first execution is provably in-flight, then race a second
	// session while the handler is still blocked on the release channel.
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first side effect never started")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.svc.mu.Lock()
		_, busy := f.svc.inFlight["job-9"]
		f.svc.mu.Unlock()
		if busy {
			break
		}
		time.Sleep(time.Millisecond)
	}
	secondWG.Add(1)
	go func() {
		defer secondWG.Done()
		_, secondErr = f.svc.ExecuteSideEffect(f.ctx, "task1", "slow", "job-9", newExec)
	}()
	// Give the blocked call time to return the in-flight error before release.
	time.Sleep(20 * time.Millisecond)
	close(release)
	firstWG.Wait()
	secondWG.Wait()

	if firstErr != nil || firstResult == nil {
		t.Fatalf("first execution failed: %v", firstErr)
	}
	if CodeOf(secondErr) != CodeSideEffectInFlight {
		t.Fatalf("concurrent call err = %v, want side_effect_in_flight", secondErr)
	}
	if atomic.LoadInt32(&runs) != 1 {
		t.Fatalf("handler ran %d times, want exactly 1", runs)
	}

	// After completion, the blocked caller can replay the stored result.
	replay, err := f.svc.ExecuteSideEffect(f.ctx, "task1", "slow", "job-9", newExec)
	if err != nil || !replay.Replayed {
		t.Fatalf("post-completion replay failed: %v %+v", err, replay)
	}
}

func TestSideEffectRejectsStaleExecutor(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")
	initiate(t, f, "task1")

	_, err := f.svc.ExecuteSideEffect(f.ctx, "task1", "notify", "email-2", oldExec)
	if CodeOf(err) != CodeStaleExecutor {
		t.Fatalf("stale executor side effect err = %v, want stale_executor", err)
	}
}
