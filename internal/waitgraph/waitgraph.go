package waitgraph

import (
	"slices"
)

// Edge describes a directed wait edge: Task waits for Target while holding Held.
type Edge struct {
	Task   string   `json:"task"`
	Target string   `json:"target"`
	Held   []string `json:"held_leases"`
	Reason string   `json:"reason"`
}

// NodeInfo carries task metadata used to rank interruptible nodes.
type NodeInfo struct {
	TaskID        string   `json:"task_id"`
	HeldLeases    []string `json:"held_leases"`
	Waiters       int      `json:"waiters"`
	Downstream    int      `json:"downstream"`
	HasCheckpoint bool     `json:"has_checkpoint"`
	CheckpointID  string   `json:"checkpoint_id"`
}

// Cycle is one detected dependency cycle.
type Cycle struct {
	Nodes  []string `json:"nodes"`
	Path   []string `json:"path"`
	Edges  []Edge   `json:"edges"`
	Length int      `json:"length"`
}

// Score explains why a node can be interrupted and how it was ranked.
type Score struct {
	TaskID         string   `json:"task_id"`
	Total          int      `json:"total_score"`
	HeldLeaseScore int      `json:"held_lease_score"`
	DownstreamPen  int      `json:"downstream_penalty"`
	WaiterPen      int      `json:"waiter_penalty"`
	NoCheckpoint   bool     `json:"no_checkpoint"`
	Reasons        []string `json:"reasons"`
	CheckpointID   string   `json:"checkpoint_id"`
}

// Reorder is a candidate plan that breaks a cycle by interrupting Victim.
type Reorder struct {
	Victim        string   `json:"victim"`
	RemovedEdges  []Edge   `json:"removed_edges"`
	NewLeaseOrder []string `json:"new_lease_order"`
	TopoOrder     []string `json:"topo_order"`
	Remaining     []Edge   `json:"remaining_edges"`
	Rationale     string   `json:"rationale"`
}

// Report is the full wait-graph analysis result.
type Report struct {
	Deadlocked    bool      `json:"deadlocked"`
	Cycles        []Cycle   `json:"cycles"`
	Interruptible []Score   `json:"interruptible"`
	Reorders      []Reorder `json:"reorders"`
	AllNodes      []string  `json:"all_nodes"`
	AllEdges      []Edge    `json:"all_edges"`
}

// Analyze builds the wait graph from edges plus node metadata, detects cycles
// (SCCs of size > 1 and self-loops), ranks interruptible nodes, and produces
// candidate reorderings that break every cycle.
func Analyze(edges []Edge, nodes map[string]NodeInfo) Report {
	adj := map[string][]string{}
	nodeSet := map[string]struct{}{}
	for _, e := range edges {
		nodeSet[e.Task] = struct{}{}
		nodeSet[e.Target] = struct{}{}
		adj[e.Task] = append(adj[e.Task], e.Target)
	}
	for id := range nodes {
		nodeSet[id] = struct{}{}
	}
	allNodes := make([]string, 0, len(nodeSet))
	for id := range nodeSet {
		allNodes = append(allNodes, id)
	}
	slices.Sort(allNodes)

	cycles := findCycles(edges, adj, allNodes)
	report := Report{
		Deadlocked: len(cycles) > 0,
		Cycles:     cycles,
		AllNodes:   allNodes,
		AllEdges:   slices.Clone(edges),
	}

	cycleNodes := map[string]struct{}{}
	for _, c := range cycles {
		for _, id := range c.Nodes {
			cycleNodes[id] = struct{}{}
		}
	}

	report.Interruptible = rankInterruptible(cycleNodes, nodes)
	report.Reorders = buildReorders(cycles, edges, adj, allNodes, nodes)
	return report
}

func edgeBetween(edges []Edge, from, to string) (Edge, bool) {
	for _, e := range edges {
		if e.Task == from && e.Target == to {
			return e, true
		}
	}
	return Edge{}, false
}
