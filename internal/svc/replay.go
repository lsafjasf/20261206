package svc

import "fmt"

// Alternative describes one substitute route for a blocked node.
type Alternative struct {
	Via   []string `json:"via,omitempty"`
	Scope Scope    `json:"scope,omitempty"`
	Note  string   `json:"note"`
}

// BlockedNode is a node that could not run, with its substitute routes.
type BlockedNode struct {
	NodeID       string        `json:"nodeId"`
	Kind         NodeKind      `json:"kind"`
	Scope        Scope         `json:"scope"`
	State        NodeState     `json:"state"`
	Reason       string        `json:"reason"`
	Alternatives []Alternative `json:"alternatives"`
}

// ReplayReport is a deterministic, replayable view of a task execution.
type ReplayReport struct {
	TaskID      string        `json:"taskId"`
	State       TaskState     `json:"state"`
	PermVersion int64         `json:"permVersion"`
	LeaseID     string        `json:"leaseId,omitempty"`
	Events      []Event       `json:"events"`
	Blocked     []BlockedNode `json:"blocked"`
}

// BuildReplay reconstructs the execution from the persisted checkpoint and
// computes alternative paths for every blocked or cancelled node: other
// plan nodes providing the same capability under a currently permitted
// scope, plus the operator-driven fallback (re-grant + resume).
func BuildReplay(t *Task, cp *Checkpoint, perms *PermissionStore) ReplayReport {
	rep := ReplayReport{
		TaskID: t.ID, State: t.State, PermVersion: cp.PermVersion,
		LeaseID: cp.LeaseID, Events: cp.Events, Blocked: []BlockedNode{},
	}
	if rep.Events == nil {
		rep.Events = []Event{}
	}
	for _, n := range t.Nodes {
		rec := cp.Nodes[n.ID]
		if rec.State != NodeBlocked && rec.State != NodeCancelled {
			continue
		}
		bn := BlockedNode{
			NodeID: n.ID, Kind: n.Kind, Scope: n.Scope,
			State: rec.State, Reason: rec.Reason, Alternatives: []Alternative{},
		}
		if n.Provides != "" {
			for _, m := range t.Nodes {
				if m.ID == n.ID || m.Provides != n.Provides {
					continue
				}
				if perms.Allowed(m.Scope) && cp.Nodes[m.ID].State != NodeCancelled {
					bn.Alternatives = append(bn.Alternatives, Alternative{
						Via:   []string{m.ID},
						Scope: m.Scope,
						Note:  fmt.Sprintf("node %q also provides %q under permitted scope %s", m.ID, m.Provides, m.Scope),
					})
				}
			}
		}
		bn.Alternatives = append(bn.Alternatives, Alternative{
			Scope: n.Scope,
			Note: fmt.Sprintf("re-grant scope %s, then POST /tasks/%s/resume with confirmTargets to re-queue",
				n.Scope, t.ID),
		})
		rep.Blocked = append(rep.Blocked, bn)
	}
	return rep
}
