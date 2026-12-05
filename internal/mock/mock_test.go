package mock

import (
	"testing"

	"deadlockctl/internal/coordinator"
)

func newMockStore(t *testing.T) coordinator.Store {
	t.Helper()
	store, err := coordinator.NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBidirectionalDependencyScenario(t *testing.T) {
	result := BidirectionalDependency(newMockStore(t))
	if !result.Passed {
		t.Fatalf("scenario failures: %v", result.Failures)
	}
	snap := result.Snapshot
	if snap == nil {
		t.Fatal("missing snapshot")
	}
	taskA := snap.Tasks["task-a"]
	if taskA.Caller.Service != "billing" || taskA.Caller.Request != "req-a" {
		t.Fatalf("caller provenance lost: %+v", taskA.Caller)
	}
	if taskA.Status != coordinator.StatusRunning {
		t.Fatalf("task-a final status = %s", taskA.Status)
	}
	taskB := snap.Tasks["task-b"]
	if taskB.Status != coordinator.StatusRunning {
		t.Fatalf("task-b should keep running after wake: %s", taskB.Status)
	}

	kinds := map[string]bool{}
	for _, res := range snap.Resolutions {
		kinds[res.Kind] = true
		if res.Version == 0 {
			t.Fatalf("resolution missing version: %+v", res)
		}
	}
	if !kinds["cancel"] || !kinds["resume"] {
		t.Fatalf("resolution kinds = %v", kinds)
	}
}

func TestWaitTimeoutScenario(t *testing.T) {
	result := WaitTimeout(newMockStore(t))
	if !result.Passed {
		t.Fatalf("scenario failures: %v", result.Failures)
	}
	snap := result.Snapshot
	w1 := snap.Tasks["waiter-1"]
	if w1.Status != coordinator.StatusFailed {
		t.Fatalf("waiter-1 status = %s", w1.Status)
	}
	if w1.Caller.Instance != "pay-3" {
		t.Fatalf("caller provenance lost: %+v", w1.Caller)
	}

	var timeout *coordinator.Resolution
	for i := range snap.Resolutions {
		if snap.Resolutions[i].Kind == "timeout" {
			timeout = &snap.Resolutions[i]
		}
	}
	if timeout == nil {
		t.Fatal("timeout resolution not persisted")
	}
	if len(timeout.Released) != 1 || timeout.Released[0] != "side-row" {
		t.Fatalf("timeout released = %v", timeout.Released)
	}
}
