package waitgraph

import "slices"

// rankInterruptible scores every node participating in a cycle. Higher total
// means cheaper to interrupt: few held leases and few downstream waiters.
func rankInterruptible(cycleNodes map[string]struct{}, nodes map[string]NodeInfo) []Score {
	var scores []Score
	for id := range cycleNodes {
		info := nodes[id]
		score := Score{
			TaskID:         id,
			HeldLeaseScore: -10 * len(info.HeldLeases),
			DownstreamPen:  -5 * info.Downstream,
			WaiterPen:      -3 * info.Waiters,
			CheckpointID:   info.CheckpointID,
		}
		score.Total = score.HeldLeaseScore + score.DownstreamPen + score.WaiterPen

		if info.HasCheckpoint {
			score.Reasons = append(score.Reasons, "has safe checkpoint "+info.CheckpointID)
		} else {
			score.NoCheckpoint = true
			score.Total -= 25
			score.Reasons = append(score.Reasons, "no safe checkpoint: restart from scratch")
		}
		if len(info.HeldLeases) > 0 {
			score.Reasons = append(score.Reasons, "holds leases "+joinSorted(info.HeldLeases))
		}
		if info.Downstream > 0 {
			score.Reasons = append(score.Reasons, "downstream waiters="+itoa(info.Downstream))
		}
		scores = append(scores, score)
	}
	slices.SortFunc(scores, func(a, b Score) int {
		if a.Total != b.Total {
			return b.Total - a.Total
		}
		return slices.Compare([]string{a.TaskID}, []string{b.TaskID})
	})
	return scores
}

// buildReorders emits one plan per interruptible node: remove its outgoing
// wait edges and verify the remaining graph is acyclic with a topo order.
func buildReorders(cycles []Cycle, edges []Edge, adj map[string][]string,
	allNodes []string, nodes map[string]NodeInfo) []Reorder {
	cycleNodes := map[string]struct{}{}
	for _, c := range cycles {
		for _, id := range c.Nodes {
			cycleNodes[id] = struct{}{}
		}
	}

	var victims []string
	for id := range cycleNodes {
		victims = append(victims, id)
	}
	slices.Sort(victims)

	var out []Reorder
	for _, victim := range victims {
		var removed, remaining []Edge
		for _, e := range edges {
			if e.Task == victim {
				removed = append(removed, e)
			} else {
				remaining = append(remaining, e)
			}
		}

		order, acyclic := topoSort(allNodes, remaining)
		info := nodes[victim]
		leaseOrder := sortedLeaseOrder(removed, info)

		r := Reorder{
			Victim:        victim,
			RemovedEdges:  removed,
			NewLeaseOrder: leaseOrder,
			TopoOrder:     order,
			Remaining:     remaining,
		}
		if !acyclic {
			r.Rationale = "interrupting " + victim + " alone leaves other cycles; repeat detection"
		} else if info.HasCheckpoint {
			r.Rationale = "interrupt " + victim + ", resume from checkpoint " + info.CheckpointID +
				", then re-acquire leases in listed order"
		} else {
			r.Rationale = "interrupt " + victim + " and restart from scratch, then re-acquire leases in listed order"
		}
		out = append(out, r)
	}
	return out
}

// topoSort is Kahn's algorithm over the remaining edges; deterministic by
// processing node ids in sorted order.
func topoSort(nodes []string, edges []Edge) ([]string, bool) {
	indegree := map[string]int{}
	next := map[string][]string{}
	for _, n := range nodes {
		indegree[n] = 0
	}
	for _, e := range edges {
		next[e.Task] = append(next[e.Task], e.Target)
		indegree[e.Target]++
	}

	ready := make([]string, 0)
	for _, n := range nodes {
		if indegree[n] == 0 {
			ready = append(ready, n)
		}
	}

	var order []string
	for len(ready) > 0 {
		node := ready[0]
		ready = ready[1:]
		order = append(order, node)
		neighbors := slices.Clone(next[node])
		slices.Sort(neighbors)
		for _, nb := range neighbors {
			indegree[nb]--
			if indegree[nb] == 0 {
				ready = append(ready, nb)
			}
		}
	}
	return order, len(order) == len(nodes)
}

func sortedLeaseOrder(removed []Edge, info NodeInfo) []string {
	seen := map[string]struct{}{}
	var order []string
	for _, e := range removed {
		seen[e.Target] = struct{}{}
		order = append(order, e.Target)
	}
	for _, lease := range info.HeldLeases {
		if _, ok := seen[lease]; !ok {
			seen[lease] = struct{}{}
			order = append(order, lease)
		}
	}
	slices.Sort(order)
	return order
}

func joinSorted(items []string) string {
	cp := slices.Clone(items)
	slices.Sort(cp)
	out := ""
	for i, item := range cp {
		if i > 0 {
			out += ","
		}
		out += item
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
