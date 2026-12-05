package main

import "sort"

// ConflictSets 按 ConflictKey 聚合提案，返回取值存在分歧的冲突集。
// 过期提案不计入票数，仅作为证据保留并标注。
func ConflictSets(proposals []Proposal, decided func(ConflictKey) (Decision, bool)) []ConflictSet {
	groups := map[string]*ConflictSet{}
	seen := map[string]map[string]map[string]bool{} // key -> value -> agent
	for _, p := range proposals {
		key := ConflictKey{
			PlannedVersion: p.PlannedVersion,
			Permission:     p.Permission,
			DataSource:     p.DataSource,
			Tool:           p.Tool,
			Param:          p.Param,
		}
		ks := key.String()
		cs, ok := groups[ks]
		if !ok {
			cs = &ConflictSet{Key: key}
			groups[ks] = cs
			seen[ks] = map[string]map[string]bool{}
		}
		if p.Stale {
			continue // 迟到值不参与计票
		}
		if seen[ks][p.Value] == nil {
			seen[ks][p.Value] = map[string]bool{}
		}
		if seen[ks][p.Value][p.AgentID] {
			continue // 同一代理对同一取值重复提交只计一次
		}
		seen[ks][p.Value][p.AgentID] = true
	}
	for ks, values := range seen {
		cs := groups[ks]
		for value, agents := range values {
			names := make([]string, 0, len(agents))
			for a := range agents {
				names = append(names, a)
			}
			sort.Strings(names)
			violation, safe := CheckSafety(cs.Key.Permission, cs.Key.Tool, cs.Key.Param, value)
			cs.Candidates = append(cs.Candidates, Candidate{
				Value:     value,
				Votes:     len(agents),
				Agents:    names,
				Safe:      safe,
				Violation: violation,
			})
		}
		sort.Slice(cs.Candidates, func(i, j int) bool {
			return cs.Candidates[i].Value < cs.Candidates[j].Value
		})
	}
	out := make([]ConflictSet, 0, len(groups))
	for _, cs := range groups {
		if len(cs.Candidates) < 2 {
			continue // 无分歧不成冲突集
		}
		if d, ok := decided(cs.Key); ok {
			cs.Resolved = true
			cs.DecisionID = d.ID
		}
		out = append(out, *cs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key.String() < out[j].Key.String() })
	return out
}
