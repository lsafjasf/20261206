// Package mock runs deterministic local scenarios: bidirectional wait
// dependencies and wait timeouts, preserving caller info and processing state.
package mock

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"deadlockctl/internal/coordinator"
)

// StepResult captures one scenario action for human-readable mock output.
type StepResult struct {
	Name    string
	OK      bool
	Detail  string
	Version int
}

// ScenarioResult bundles every step plus the final persisted snapshot.
type ScenarioResult struct {
	Name     string
	Steps    []StepResult
	Snapshot *coordinator.Snapshot
	Passed   bool
	Failures []string
}

func (r *ScenarioResult) fail(format string, args ...any) {
	r.Passed = false
	r.Failures = append(r.Failures, fmt.Sprintf(format, args...))
}

func (r *ScenarioResult) step(name string, ok bool, detail string, version int) {
	r.Steps = append(r.Steps, StepResult{Name: name, OK: ok, Detail: detail, Version: version})
}

// BidirectionalDependency creates tasks A and B that hold one lease each and
// then wait on each other, producing a 2-node cycle. A safe checkpoint exists
// so resolution can resume from it after human cancellation.
func BidirectionalDependency(store coordinator.Store) *ScenarioResult {
	clock := coordinator.NewFakeClock(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	engine := coordinator.NewWithClock(store, clock)
	result := &ScenarioResult{Name: "bidirectional_dependency", Passed: true}

	mustRegister(engine, result, "task-a", coordinator.Caller{
		Service: "billing", Instance: "billing-1", Request: "req-a"})
	mustRegister(engine, result, "task-b", coordinator.Caller{
		Service: "inventory", Instance: "inventory-7", Request: "req-b"})

	if _, err := engine.AddCheckpoint("task-a", true, "after journal flush"); err != nil {
		result.fail("checkpoint task-a: %v", err)
	}
	if _, err := engine.AddCheckpoint("task-a", false, "mid-flush unsafe point"); err != nil {
		result.fail("unsafe checkpoint task-a: %v", err)
	}
	if _, err := engine.AddCheckpoint("task-b", false, "mid-write unsafe point"); err != nil {
		result.fail("checkpoint task-b: %v", err)
	}

	if err := engine.AcquireLease("task-a", "lease-1", "a needs lease-1", 0, 0); err != nil {
		result.fail("a acquire lease-1: %v", err)
	}
	result.step("a acquires lease-1", true, "held", engine.Version())

	if err := engine.AcquireLease("task-b", "lease-2", "b needs lease-2", 0, 0); err != nil {
		result.fail("b acquire lease-2: %v", err)
	}
	result.step("b acquires lease-2", true, "held", engine.Version())

	// A blocks waiting for lease-2 held by B.
	if err := engine.AcquireLease("task-a", "lease-2", "a waits for b", 0, 0); err != nil {
		result.fail("a waiting on lease-2: %v", err)
	}
	result.step("a waits on lease-2 (holder task-b)", true, "blocked", engine.Version())

	// B waiting for lease-1 held by A closes the cycle and must be rejected.
	err := engine.AcquireLease("task-b", "lease-1", "b waits for a", 0, 0)
	var deadlock *coordinator.DeadlockError
	if !errors.As(err, &deadlock) {
		result.fail("expected DeadlockError, got %v", err)
	} else {
		result.step("b waits on lease-1 -> cycle rejected", true,
			fmt.Sprintf("cycle path %v", deadlock.Path), engine.Version())
	}

	report := engine.Analyze()
	if !report.Deadlocked || len(report.Cycles) == 0 {
		result.fail("analyze must report the a<->b cycle")
	}
	if len(report.Interruptible) == 0 || len(report.Reorders) == 0 {
		result.fail("analysis must list interruptible nodes and reorders")
	}

	// Human cancels A: lease-1 is released and downstream B becomes runnable.
	res, err := engine.CancelTask("task-a", "operator abort to break cycle")
	if err != nil {
		result.fail("cancel task-a: %v", err)
	}
	result.step("operator cancels task-a", true,
		fmt.Sprintf("released=%v woken=%v", res.Released, res.WakeUps), engine.Version())

	taskA, _ := engine.Task("task-a")
	if taskA.Status != coordinator.StatusCancelled {
		result.fail("task-a status = %s, want cancelled", taskA.Status)
	}
	if taskA.Caller.Request != "req-a" {
		result.fail("caller provenance lost for task-a: %+v", taskA.Caller)
	}

	// Resume only from the safe checkpoint; the unsafe one must be rejected.
	if _, err := engine.Resume("task-a", taskA.Checkpoints[1].ID, "try unsafe resume"); err == nil {
		result.fail("resume from unsafe checkpoint unexpectedly allowed")
	}
	if _, err := engine.Resume("task-a", taskA.Checkpoints[0].ID, "resume after journal"); err != nil {
		result.fail("safe resume failed: %v", err)
	}
	restored, _ := engine.Task("task-a")
	if restored.Status != coordinator.StatusRunning {
		result.fail("task-a status after resume = %s", restored.Status)
	}
	result.step("task-a resumes from safe checkpoint", true,
		restored.LastCheckpointID, engine.Version())

	result.Snapshot = engine.Snapshot()
	assertResolutionKinds(result, result.Snapshot, []string{"cancel", "resume"})
	return result
}

func mustRegister(engine *coordinator.Engine, r *ScenarioResult, id string, caller coordinator.Caller) {
	if _, err := engine.RegisterTask(id, caller, "scenario "+id); err != nil {
		r.fail("register %s: %v", id, err)
	}
	r.step("register "+id, true, caller.Service+" / "+caller.Request, engine.Version())
}

func assertResolutionKinds(r *ScenarioResult, snap *coordinator.Snapshot, want []string) {
	got := map[string]bool{}
	for _, res := range snap.Resolutions {
		got[res.Kind] = true
	}
	for _, kind := range want {
		if !got[kind] {
			r.fail("missing resolution kind %q in snapshot", kind)
		}
	}
}

// Format renders a scenario result as plain text for the demo command.
func Format(r *ScenarioResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "scenario: %s (passed=%t)\n", r.Name, r.Passed)
	for _, step := range r.Steps {
		mark := "ok"
		if !step.OK {
			mark = "fail"
		}
		fmt.Fprintf(&b, "  [%s v%d] %s — %s\n", mark, step.Version, step.Name, step.Detail)
	}
	if len(r.Failures) > 0 {
		b.WriteString("  failures:\n")
		for _, msg := range r.Failures {
			fmt.Fprintf(&b, "    - %s\n", msg)
		}
	}
	return b.String()
}
