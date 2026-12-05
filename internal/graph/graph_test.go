package graph

import (
	"reflect"
	"testing"
)

func TestDetectCyclesLinear(t *testing.T) {
	g := New()
	g.AddEdge("a", "b", EdgeReference)
	g.AddEdge("b", "c", EdgeReference)
	if cycles := g.DetectCycles(); len(cycles) != 0 {
		t.Fatalf("expected no cycles, got %+v", cycles)
	}
	if got := g.CyclicNodes(); len(got) != 0 {
		t.Fatalf("expected no cyclic nodes, got %v", got)
	}
}

func TestDetectCyclesThreeNodeSCC(t *testing.T) {
	g := New()
	g.AddEdge("a", "b", EdgeReference)
	g.AddEdge("b", "c", EdgeException)
	g.AddEdge("c", "a", EdgeReference)

	cycles := g.DetectCycles()
	if len(cycles) != 1 {
		t.Fatalf("expected one cycle, got %d", len(cycles))
	}
	if !reflect.DeepEqual(cycles[0].Nodes, []string{"a", "b", "c"}) {
		t.Fatalf("unexpected cycle nodes: %v", cycles[0].Nodes)
	}
	if len(cycles[0].Edges) != 3 {
		t.Fatalf("expected three cycle edges, got %d", len(cycles[0].Edges))
	}
}

func TestDetectCyclesSelfLoop(t *testing.T) {
	g := New()
	g.AddEdge("x", "x", EdgeReference)
	cycles := g.DetectCycles()
	if len(cycles) != 1 || !reflect.DeepEqual(cycles[0].Nodes, []string{"x"}) {
		t.Fatalf("expected self-loop cycle, got %+v", cycles)
	}
}

func TestMultipleDistinctCyclesSorted(t *testing.T) {
	g := New()
	g.AddEdge("a", "b", EdgeReference)
	g.AddEdge("b", "a", EdgeReference)
	g.AddEdge("c", "d", EdgeReference)
	g.AddEdge("d", "c", EdgeReference)

	cycles := g.DetectCycles()
	if len(cycles) != 2 {
		t.Fatalf("expected two cycles, got %d", len(cycles))
	}
	if cycles[0].Nodes[0] != "a" || cycles[1].Nodes[0] != "c" {
		t.Fatalf("cycles not sorted: %v %v", cycles[0].Nodes, cycles[1].Nodes)
	}
}

func TestReachability(t *testing.T) {
	g := New()
	g.AddEdge("a", "b", EdgeReference)
	g.AddEdge("b", "c", EdgeReference)
	g.AddEdge("d", "a", EdgeReference)

	if !g.Reachability("a")["c"] {
		t.Fatal("forward reachability should include c")
	}
	reverse := g.ReverseReachability("c")
	if !reverse["a"] || !reverse["d"] {
		t.Fatalf("reverse reachability missing ancestors: %v", reverse)
	}
}

func TestDuplicateEdgesDeduped(t *testing.T) {
	g := New()
	g.AddEdge("a", "b", EdgeReference)
	g.AddEdge("a", "b", EdgeReference)
	if got := g.EdgesFrom("a"); len(got) != 1 {
		t.Fatalf("expected deduped edge, got %v", got)
	}
}
