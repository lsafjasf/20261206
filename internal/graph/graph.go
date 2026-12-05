// Package graph builds the obligation relationship graph and detects cycles.
//
// Every relation is a directed edge. References (clause A quotes clause B) and
// exception relations (clause A excepts clause B) both participate in cycle
// detection, because either one can produce a circular dependency.
package graph

import "sort"

type EdgeKind string

const (
	EdgeReference EdgeKind = "reference"
	EdgeException EdgeKind = "exception"
)

type Edge struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Kind EdgeKind `json:"kind"`
}

type Graph struct {
	Nodes map[string]bool
	edges map[string][]Edge
}

func New() *Graph {
	return &Graph{Nodes: map[string]bool{}, edges: map[string][]Edge{}}
}

func (g *Graph) AddNode(id string) { g.Nodes[id] = true }

// AddEdge registers both endpoints and a directed relation. Duplicate edges
// with the same kind are ignored.
func (g *Graph) AddEdge(from, to string, kind EdgeKind) {
	g.AddNode(from)
	g.AddNode(to)
	for _, e := range g.edges[from] {
		if e.To == to && e.Kind == kind {
			return
		}
	}
	g.edges[from] = append(g.edges[from], Edge{From: from, To: to, Kind: kind})
}

func (g *Graph) EdgesFrom(id string) []Edge {
	out := append([]Edge(nil), g.edges[id]...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func (g *Graph) sortedNodes() []string {
	ids := make([]string, 0, len(g.Nodes))
	for id := range g.Nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Cycle is one strongly connected component containing a real cycle: either
// more than one node, or a single node with a self edge.
type Cycle struct {
	Nodes []string `json:"nodes"`
	Edges []Edge   `json:"edges"`
}

// DetectCycles runs Tarjan's strongly-connected-components algorithm and
// returns every non-trivial SCC. Results are deterministic: nodes inside a
// cycle are sorted, and cycles are sorted by their first node.
func (g *Graph) DetectCycles() []Cycle {
	index := 0
	indices := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	stack := []string{}
	var sccs [][]string

	var strongConnect func(v string)
	strongConnect = func(v string) {
		indices[v] = index
		low[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true

		for _, e := range g.edges[v] {
			w := e.To
			if _, ok := indices[w]; !ok {
				strongConnect(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] && indices[w] < low[v] {
				low[v] = indices[w]
			}
		}

		if low[v] == indices[v] {
			var component []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				component = append(component, w)
				if w == v {
					break
				}
			}
			sccs = append(sccs, component)
		}
	}

	for _, id := range g.sortedNodes() {
		if _, ok := indices[id]; !ok {
			strongConnect(id)
		}
	}

	cycles := make([]Cycle, 0)
	for _, component := range sccs {
		member := map[string]bool{}
		for _, id := range component {
			member[id] = true
		}
		selfLoop := false
		var cycleEdges []Edge
		for _, from := range component {
			for _, e := range g.edges[from] {
				if member[e.To] {
					cycleEdges = append(cycleEdges, e)
					if e.To == from {
						selfLoop = true
					}
				}
			}
		}
		if len(component) > 1 || selfLoop {
			sort.Strings(component)
			sort.Slice(cycleEdges, func(i, j int) bool {
				if cycleEdges[i].From != cycleEdges[j].From {
					return cycleEdges[i].From < cycleEdges[j].From
				}
				if cycleEdges[i].To != cycleEdges[j].To {
					return cycleEdges[i].To < cycleEdges[j].To
				}
				return cycleEdges[i].Kind < cycleEdges[j].Kind
			})
			cycles = append(cycles, Cycle{Nodes: component, Edges: cycleEdges})
		}
	}
	sort.Slice(cycles, func(i, j int) bool {
		return cycles[i].Nodes[0] < cycles[j].Nodes[0]
	})
	return cycles
}

// CyclicNodes returns the set of every node participating in a cycle.
func (g *Graph) CyclicNodes() map[string]bool {
	cyclic := map[string]bool{}
	for _, cycle := range g.DetectCycles() {
		for _, id := range cycle.Nodes {
			cyclic[id] = true
		}
	}
	return cyclic
}

// Reachability returns every node reachable from start following edges.
func (g *Graph) Reachability(start string) map[string]bool {
	seen := map[string]bool{}
	queue := []string{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, e := range g.edges[cur] {
			if !seen[e.To] {
				queue = append(queue, e.To)
			}
		}
	}
	return seen
}

// ReverseReachability returns every node that can reach start.
func (g *Graph) ReverseReachability(start string) map[string]bool {
	reverse := map[string][]string{}
	for from, edges := range g.edges {
		for _, e := range edges {
			reverse[e.To] = append(reverse[e.To], from)
		}
	}
	seen := map[string]bool{}
	queue := []string{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, from := range reverse[cur] {
			if !seen[from] {
				queue = append(queue, from)
			}
		}
	}
	return seen
}
