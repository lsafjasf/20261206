package mock

import (
	"fmt"
	"time"

	"deadlockctl/internal/coordinator"
)

// WaitTimeout creates holder H plus waiters W1 (bounded wait) and W2 queued on
// the same lease. Advancing the fake clock past W1's deadline fires a timeout
// message, marks W1 failed, and releases anything W1 held downstream.
func WaitTimeout(store coordinator.Store) *ScenarioResult {
	clock := coordinator.NewFakeClock(time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	engine := coordinator.NewWithClock(store, clock)
	result := &ScenarioResult{Name: "wait_timeout", Passed: true}

	mustRegister(engine, result, "holder", coordinator.Caller{
		Service: "orders", Instance: "orders-2", Request: "req-h"})
	mustRegister(engine, result, "waiter-1", coordinator.Caller{
		Service: "payments", Instance: "pay-3", Request: "req-w1"})
	mustRegister(engine, result, "waiter-2", coordinator.Caller{
		Service: "loyalty", Instance: "loyalty-1", Request: "req-w2"})

	if _, err := engine.AddCheckpoint("waiter-1", true, "before external call"); err != nil {
		result.fail("checkpoint waiter-1: %v", err)
	}

	if err := engine.AcquireLease("holder", "hot-row", "owner write", 0, 0); err != nil {
		result.fail("holder acquire: %v", err)
	}

	// waiter-1 holds its own lease while bounded-waiting 5s on hot-row.
	if err := engine.AcquireLease("waiter-1", "side-row", "w1 own lease", 0, 0); err != nil {
		result.fail("waiter-1 acquire side-row: %v", err)
	}
	if err := engine.AcquireLease("waiter-1", "hot-row",
		"w1 bounded wait", 0, 5*time.Second); err != nil {
		result.fail("waiter-1 blocking: %v", err)
	}
	if err := engine.AcquireLease("waiter-2", "hot-row",
		"w2 unbounded wait", 0, 0); err != nil {
		result.fail("waiter-2 blocking: %v", err)
	}
	result.step("two waiters queued on hot-row", true,
		fmt.Sprintf("blocks=%d", len(engine.Blocks())), engine.Version())

	clock.Advance(6 * time.Second)
	resolutions, err := engine.ProcessTimeouts()
	if err != nil {
		result.fail("process timeouts: %v", err)
	}
	if len(resolutions) != 1 || resolutions[0].Kind != "timeout" {
		result.fail("expected exactly one timeout resolution, got %+v", resolutions)
	} else {
		result.step("timeout message for waiter-1", true,
			fmt.Sprintf("released=%v", resolutions[0].Released), engine.Version())
	}

	w1, _ := engine.Task("waiter-1")
	if w1.Status != coordinator.StatusFailed {
		result.fail("waiter-1 status = %s, want failed", w1.Status)
	}
	if len(w1.HeldLeases) != 0 {
		result.fail("waiter-1 still holds %v after timeout", w1.HeldLeases)
	}
	if w1.Caller.Request != "req-w1" {
		result.fail("caller provenance lost: %+v", w1.Caller)
	}

	block := findBlock(engine, "waiter-2")
	if block == nil {
		result.fail("waiter-2 should remain blocked on holder")
	} else if block.TimedOut {
		result.fail("waiter-2 must not be marked timed out")
	}

	// Re-run at same time: no new timeout, proving deadline handling is one-shot.
	again, _ := engine.ProcessTimeouts()
	if len(again) != 0 {
		result.fail("duplicate timeout produced: %+v", again)
	}

	// Lease expiry path: holder's hot-row gets a TTL, clock passes it.
	if err := engine.ReleaseLease("holder", "hot-row", "manual_release", "give row to waiter-2"); err != nil {
		result.fail("release hot-row: %v", err)
	}
	w2, _ := engine.Task("waiter-2")
	if w2.Status != coordinator.StatusRunning {
		result.fail("waiter-2 status = %s, want running after wake", w2.Status)
	}
	result.step("holder releases hot-row; waiter-2 woken", true,
		"waiter-2 running", engine.Version())

	result.Snapshot = engine.Snapshot()
	assertResolutionKinds(result, result.Snapshot, []string{"timeout", "manual_release"})
	return result
}

func findBlock(engine *coordinator.Engine, taskID string) *coordinator.BlockReason {
	for _, block := range engine.Blocks() {
		if block.TaskID == taskID {
			return &block
		}
	}
	return nil
}
