package svc

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Run executes every runnable node of the task in dependency order.
// Before each action it re-verifies the node's scope against the live
// permission snapshot. On revocation: unstarted writes are cancelled
// immediately, unstarted reads are blocked, and in-flight results are
// settled by accept().
func (e *Executor) Run(ctx context.Context, taskID, operator string) (*Checkpoint, error) {
	unlock := e.lockTask(taskID)
	defer unlock()

	t, err := e.Store.LoadTask(taskID)
	if err != nil {
		return nil, err
	}
	cp, err := e.Store.LoadCheckpoint(taskID, t)
	if err != nil {
		return nil, err
	}
	if cp.LeaseID == "" || !e.Valid(cp.LeaseID) {
		e.issueLease(cp, operator)
		if err := e.saveCheckpoint(cp); err != nil {
			return nil, err
		}
	}
	order, err := topoOrder(t.Nodes)
	if err != nil {
		return nil, err
	}
	byID := map[string]Node{}
	for _, n := range t.Nodes {
		byID[n.ID] = n
	}
	t.State = TaskRunning
	for _, id := range order {
		n := byID[id]
		rec := cp.Nodes[id]
		if rec.State == NodeDone || rec.State == NodeCancelled {
			continue
		}
		if !depsDone(n, cp) {
			continue
		}
		// Re-verify scope against the live snapshot before the next action.
		if !e.Perms.Allowed(n.Scope) {
			rec = e.deny(cp, n, rec, "scope not permitted at pre-action check")
			cp.Nodes[id] = rec
			if err := e.saveCheckpoint(cp); err != nil {
				return nil, err
			}
			continue
		}
		a := Approval{
			ID: newID("appr"), NodeID: n.ID, LeaseID: cp.LeaseID,
			Kind: n.Kind, Scope: n.Scope, PermVersion: e.Perms.Version(), IssuedAt: e.now(),
		}
		rec.State = NodeRunning
		cp.Nodes[id] = rec
		e.addEvent(cp, id, EvDispatched, fmt.Sprintf("approval %s lease %s", a.ID, a.LeaseID))
		if err := e.saveCheckpoint(cp); err != nil {
			return nil, err
		}
		res, derr := e.Gate.Dispatch(ctx, a, n)
		if derr != nil {
			rec = cp.Nodes[id]
			switch {
			case errors.Is(derr, ErrRevoked) && n.Kind == NodeWrite:
				rec.State, rec.Reason = NodeCancelled, "revoked at dispatch: "+string(n.Scope)
				e.addEvent(cp, id, EvCancelled, rec.Reason)
			case errors.Is(derr, ErrRevoked):
				rec.State, rec.Reason = NodeBlocked, "revoked at dispatch: "+string(n.Scope)
				e.addEvent(cp, id, EvBlocked, rec.Reason)
			default:
				rec.State, rec.Reason = NodeBlocked, "dispatch error: "+derr.Error()
				e.addEvent(cp, id, EvBlocked, rec.Reason)
			}
			cp.Nodes[id] = rec
			if err := e.saveCheckpoint(cp); err != nil {
				return nil, err
			}
			continue
		}
		e.accept(cp, n, res)
		if err := e.saveCheckpoint(cp); err != nil {
			return nil, err
		}
	}
	// Sweep: nodes still pending whose dependencies failed are blocked.
	for _, n := range t.Nodes {
		rec := cp.Nodes[n.ID]
		if rec.State != NodePending {
			continue
		}
		if !depsDone(n, cp) {
			rec.State = NodeBlocked
			rec.Reason = "dependency not completed"
			cp.Nodes[n.ID] = rec
			e.addEvent(cp, n.ID, EvBlocked, rec.Reason)
		}
	}
	t.State = deriveState(t, cp)
	if err := e.Store.SaveTask(t); err != nil {
		return nil, err
	}
	if err := e.saveCheckpoint(cp); err != nil {
		return nil, err
	}
	return cp, nil
}

// deny settles a node whose scope check failed before dispatch.
func (e *Executor) deny(cp *Checkpoint, n Node, rec NodeRecord, why string) NodeRecord {
	if n.Kind == NodeWrite {
		rec.State = NodeCancelled
		rec.Reason = fmt.Sprintf("unstarted write cancelled: %s (%s)", n.Scope, why)
		e.addEvent(cp, n.ID, EvCancelled, rec.Reason)
		return rec
	}
	rec.State = NodeBlocked
	rec.Reason = fmt.Sprintf("%s (%s)", n.Scope, why)
	e.addEvent(cp, n.ID, EvBlocked, rec.Reason)
	return rec
}

// accept settles a dispatched result. Approved in-flight reads may finish
// after a revocation; write results that land after revocation are
// invalidated, as are results on stale leases.
func (e *Executor) accept(cp *Checkpoint, n Node, res Result) {
	rec := cp.Nodes[n.ID]
	if res.LeaseID != cp.LeaseID {
		e.addEvent(cp, n.ID, EvInvalidated,
			fmt.Sprintf("late subtask result on stale lease %s (current %s); discarded", res.LeaseID, cp.LeaseID))
		return
	}
	if rec.State != NodeRunning {
		e.addEvent(cp, n.ID, EvInvalidated, "late or duplicate result for non-running node; discarded")
		return
	}
	if !e.Perms.Allowed(n.Scope) {
		if n.Kind == NodeRead {
			rec.State = NodeDone
			rec.Result = res.Output
			rec.Reason = "approved read finished after revocation"
			e.addEvent(cp, n.ID, EvCompleted, rec.Reason)
		} else {
			rec.State = NodeCancelled
			rec.Reason = "write result invalidated: scope revoked while in flight"
			e.addEvent(cp, n.ID, EvInvalidated, rec.Reason)
		}
		cp.Nodes[n.ID] = rec
		return
	}
	rec.State = NodeDone
	rec.Result = res.Output
	rec.Reason = ""
	cp.Nodes[n.ID] = rec
	e.addEvent(cp, n.ID, EvCompleted, "approval "+res.ApprovalID)
}

// SubmitResult is the entry point for asynchronous subtask results.
// Results on stale leases or for non-running nodes are invalidated.
func (e *Executor) SubmitResult(taskID string, res Result) error {
	unlock := e.lockTask(taskID)
	defer unlock()
	t, err := e.Store.LoadTask(taskID)
	if err != nil {
		return err
	}
	cp, err := e.Store.LoadCheckpoint(taskID, t)
	if err != nil {
		return err
	}
	var node *Node
	for i := range t.Nodes {
		if t.Nodes[i].ID == res.NodeID {
			node = &t.Nodes[i]
		}
	}
	if node == nil {
		return fmt.Errorf("svc: unknown node %q", res.NodeID)
	}
	if res.LeaseID != cp.LeaseID || cp.Nodes[res.NodeID].State != NodeRunning {
		e.addEvent(cp, res.NodeID, EvInvalidated,
			fmt.Sprintf("late subtask result discarded (lease %s, current %s)", res.LeaseID, cp.LeaseID))
		if err := e.saveCheckpoint(cp); err != nil {
			return err
		}
		return ErrLateResult
	}
	e.accept(cp, *node, res)
	t.State = deriveState(t, cp)
	if err := e.Store.SaveTask(t); err != nil {
		return err
	}
	return e.saveCheckpoint(cp)
}

var ErrTargetMismatch = errors.New("svc: confirmTargets does not match pending targets")

// Resume re-confirms the outstanding targets, invalidates all old leases,
// issues a fresh lease and re-queues every unfinished node. The operator
// is recorded in the checkpoint events and the audit log.
func (e *Executor) Resume(taskID, operator string, confirmTargets []string) (Lease, error) {
	if operator == "" {
		return Lease{}, errors.New("svc: operator is required")
	}
	unlock := e.lockTask(taskID)
	defer unlock()
	t, err := e.Store.LoadTask(taskID)
	if err != nil {
		return Lease{}, err
	}
	cp, err := e.Store.LoadCheckpoint(taskID, t)
	if err != nil {
		return Lease{}, err
	}
	want := map[string]bool{}
	for _, n := range t.Nodes {
		if cp.Nodes[n.ID].State == NodeDone {
			continue
		}
		for _, tg := range n.Targets {
			want[tg] = true
		}
	}
	got := map[string]bool{}
	for _, tg := range confirmTargets {
		got[tg] = true
	}
	if !equalSet(want, got) {
		return Lease{}, fmt.Errorf("%w: want %s, got %s",
			ErrTargetMismatch, sortedKeys(want), sortedKeys(got))
	}
	lease := e.issueLease(cp, operator) // old leases invalidated here
	for _, n := range t.Nodes {
		rec := cp.Nodes[n.ID]
		if rec.State == NodeDone {
			continue
		}
		rec.State = NodePending
		rec.Reason = "re-confirmed by " + operator
		cp.Nodes[n.ID] = rec
	}
	e.addEvent(cp, "", EvResumed,
		fmt.Sprintf("operator %q re-confirmed targets: %s", operator, sortedKeys(want)))
	t.State = TaskPending
	if err := e.Store.SaveTask(t); err != nil {
		return Lease{}, err
	}
	if err := e.saveCheckpoint(cp); err != nil {
		return Lease{}, err
	}
	_ = e.Store.AppendAudit(AuditEntry{
		At: e.now(), Operator: operator, Action: "resume", TaskID: taskID,
		Detail: "targets re-confirmed: " + sortedKeys(want) + "; new lease " + lease.ID,
	})
	return lease, nil
}

func depsDone(n Node, cp *Checkpoint) bool {
	for _, d := range n.DependsOn {
		if cp.Nodes[d].State != NodeDone {
			return false
		}
	}
	return true
}

func deriveState(t *Task, cp *Checkpoint) TaskState {
	allDone := true
	anyBlocked := false
	for _, n := range t.Nodes {
		switch cp.Nodes[n.ID].State {
		case NodeDone:
		case NodeBlocked, NodeCancelled:
			allDone, anyBlocked = false, true
		default:
			allDone = false
		}
	}
	switch {
	case allDone:
		return TaskCompleted
	case anyBlocked:
		return TaskBlocked
	default:
		return TaskRunning
	}
}

func equalSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func sortedKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}
