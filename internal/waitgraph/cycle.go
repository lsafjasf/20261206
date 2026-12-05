package waitgraph

import "slices"

// findCycles returns all non-trivial strongly connected components plus
// explicit self-loops, each rendered as an ordered node path.
func findCycles(edges []Edge, adj map[string][]string, allNodes []string) []Cycle {
	index := 0
	indices := map[string]int{}
	lowlink := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var sccs [][]string

	var strongConnect func(v string)
	strongConnect = func(v string) {
		indices[v] = index
		lowlink[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true

		for _, w := range adj[v] {
			if _, seen := indices[w]; !seen {
				strongConnect(w)
				lowlink[v] = min(lowlink[v], lowlink[w])
			} else if onStack[w] {
				lowlink[v] = min(lowlink[v], indices[w])
			}
		}

		if lowlink[v] == indices[v] {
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

	for _, node := range allNodes {
		if _, seen := indices[node]; !seen {
			strongConnect(node)
		}
	}

	selfLoops := map[string]bool{}
	for _, e := range edges {
		if e.Task == e.Target {
			selfLoops[e.Task] = true
		}
	}

	var cycles []Cycle
	for _, component := range sccs {
		slices.Sort(component)
		members := map[string]bool{}
		for _, id := range component {
			members[id] = true
		}
		if len(component) > 1 {
			cycles = append(cycles, renderCycle(component, edges, members))
		}
		for _, id := range component {
			if selfLoops[id] {
				cycles = append(cycles, renderCycle([]string{id}, edges, map[string]bool{id: true}))
			}
		}
	}
	slices.SortFunc(cycles, func(a, b Cycle) int {
		return slices.Compare(a.Nodes, b.Nodes)
	})
	return cycles
}

// renderCycle orders SCC members into a closed path following real edges,
// falling back to the sorted member list when no path can be reconstructed.
func renderCycle(members []string, edges []Edge, memberSet map[string]bool) Cycle {
	path := make([]string, 0, len(members)+1)
	used := map[string]bool{}
	start := members[0]
	current := start

	for {
		path = append(path, current)
		used[current] = true
		next := ""
		for _, e := range edges {
			if e.Task != current || !memberSet[e.Target] || used[e.Target] {
				continue
			}
			next = e.Target
			break
		}
		if next == "" {
			break
		}
		current = next
	}
	if len(members) > 1 {
		if _, ok := edgeBetween(edges, current, start); ok {
			path = append(path, start)
		}
	}

	var cycleEdges []Edge
	for i := 0; i+1 < len(path); i++ {
		if e, ok := edgeBetween(edges, path[i], path[i+1]); ok {
			cycleEdges = append(cycleEdges, e)
		}
	}
	if len(members) == 1 {
		if e, ok := edgeBetween(edges, start, start); ok {
			cycleEdges = append(cycleEdges, e)
			path = []string{start, start}
		}
	}

	return Cycle{
		Nodes:  slices.Clone(members),
		Path:   path,
		Edges:  cycleEdges,
		Length: len(members),
	}
}
