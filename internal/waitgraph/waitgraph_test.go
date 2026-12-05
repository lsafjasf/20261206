package waitgraph

import "testing"

func TestAnalyzeBidirectionalCycle(t *testing.T) {
	edges := []Edge{
		{Task: "a", Target: "b", Held: []string{"l1"}, Reason: "a wants b"},
		{Task: "b", Target: "a", Held: []string{"l2"}, Reason: "b wants a"},
	}
	nodes := map[string]NodeInfo{
		"a": {TaskID: "a", HeldLeases: []string{"l1"}, HasCheckpoint: true, CheckpointID: "cp-a"},
		"b": {TaskID: "b", HeldLeases: []string{"l2"}, Downstream: 1},
	}

	report := Analyze(edges, nodes)
	if !report.Deadlocked {
		t.Fatal("expected deadlock")
	}
	if len(report.Cycles) != 1 {
		t.Fatalf("cycles = %d, want 1", len(report.Cycles))
	}
	cycle := report.Cycles[0]
	if len(cycle.Nodes) != 2 || cycle.Nodes[0] != "a" || cycle.Nodes[1] != "b" {
		t.Fatalf("unexpected cycle nodes %v", cycle.Nodes)
	}
	if len(cycle.Path) != 3 {
		t.Fatalf("cycle path should close, got %v", cycle.Path)
	}

	if len(report.Interruptible) != 2 {
		t.Fatalf("scores = %d, want 2", len(report.Interruptible))
	}
	// a has a safe checkpoint, b does not: a must rank higher.
	if report.Interruptible[0].TaskID != "a" {
		t.Fatalf("top interruptible = %s, want a", report.Interruptible[0].TaskID)
	}

	if len(report.Reorders) != 2 {
		t.Fatalf("reorders = %d, want 2", len(report.Reorders))
	}
	for _, reorder := range report.Reorders {
		if len(reorder.TopoOrder) != len(report.AllNodes) {
			t.Fatalf("topo order %v does not cover all nodes", reorder.TopoOrder)
		}
		if len(reorder.RemovedEdges) == 0 {
			t.Fatalf("reorder for %s removes no edges", reorder.Victim)
		}
	}
}

func TestAnalyzeAcyclicGraph(t *testing.T) {
	edges := []Edge{
		{Task: "a", Target: "b"},
		{Task: "b", Target: "c"},
	}
	report := Analyze(edges, map[string]NodeInfo{})
	if report.Deadlocked {
		t.Fatal("did not expect deadlock")
	}
	if len(report.Cycles) != 0 || len(report.Reorders) != 0 {
		t.Fatalf("acyclic graph produced cycles=%d reorders=%d",
			len(report.Cycles), len(report.Reorders))
	}
}

func TestAnalyzeSelfLoop(t *testing.T) {
	report := Analyze([]Edge{{Task: "solo", Target: "solo", Reason: "self wait"}},
		map[string]NodeInfo{"solo": {TaskID: "solo"}})
	if !report.Deadlocked || len(report.Cycles) != 1 {
		t.Fatalf("self-loop not detected: %+v", report)
	}
	if report.Cycles[0].Length != 1 {
		t.Fatalf("self-loop length = %d", report.Cycles[0].Length)
	}
}

func TestAnalyzeThreeNodeCycleWithExtraEdge(t *testing.T) {
	edges := []Edge{
		{Task: "a", Target: "b"},
		{Task: "b", Target: "c"},
		{Task: "c", Target: "a"},
		{Task: "d", Target: "a"},
	}
	report := Analyze(edges, map[string]NodeInfo{})
	if len(report.Cycles) != 1 || len(report.Cycles[0].Nodes) != 3 {
		t.Fatalf("unexpected cycles %+v", report.Cycles)
	}
	reorder := report.Reorders[0]
	if len(reorder.TopoOrder) != 4 {
		t.Fatalf("topo order must still include d: %v", reorder.TopoOrder)
	}
}
