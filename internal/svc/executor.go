package svc

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var ErrLateResult = errors.New("svc: late or duplicate subtask result")

// Executor runs task nodes, re-verifying permission scope before every
// action and persisting a checkpoint after every transition.
type Executor struct {
	Perms    *PermissionStore
	Store    *Store
	Gate     Gateway
	LeaseTTL time.Duration

	mu        sync.Mutex // guards taskLocks only
	taskLocks map[string]*sync.Mutex
	now       func() time.Time
}

func NewExecutor(perms *PermissionStore, store *Store, gate Gateway) *Executor {
	return &Executor{
		Perms: perms, Store: store, Gate: gate,
		LeaseTTL: 5 * time.Minute, taskLocks: map[string]*sync.Mutex{}, now: time.Now,
	}
}

func (e *Executor) lockTask(taskID string) func() {
	e.mu.Lock()
	l, ok := e.taskLocks[taskID]
	if !ok {
		l = &sync.Mutex{}
		e.taskLocks[taskID] = l
	}
	e.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func newLeaseID(taskID string) string { return "lease-" + taskID + "-" + newID("x")[2:] }

// Valid reports whether leaseID is the owning task's current, unrevoked and
// unexpired lease. It reads the persisted checkpoint, so it stays correct
// across restarts and is safe to call from the gateway mid-dispatch.
func (e *Executor) Valid(leaseID string) bool {
	if !strings.HasPrefix(leaseID, "lease-") {
		return false
	}
	rest := strings.TrimPrefix(leaseID, "lease-")
	idx := strings.LastIndex(rest, "-")
	if idx <= 0 {
		return false
	}
	taskID := rest[:idx]
	t, err := e.Store.LoadTask(taskID)
	if err != nil {
		return false
	}
	cp, err := e.Store.LoadCheckpoint(taskID, t)
	if err != nil {
		return false
	}
	if cp.LeaseID != leaseID {
		return false
	}
	for _, l := range cp.Leases {
		if l.ID == leaseID {
			return !l.Revoked && e.now().Before(l.ExpiresAt)
		}
	}
	return false
}

func (e *Executor) addEvent(cp *Checkpoint, nodeID, typ, detail string) {
	cp.Events = append(cp.Events, Event{
		Seq: len(cp.Events) + 1, At: e.now(), NodeID: nodeID, Type: typ, Detail: detail,
	})
}

func (e *Executor) saveCheckpoint(cp *Checkpoint) error {
	cp.PermVersion = e.Perms.Version()
	cp.UpdatedAt = e.now()
	return e.Store.SaveCheckpoint(cp)
}

// issueLease revokes every existing lease and appends a fresh current one.
func (e *Executor) issueLease(cp *Checkpoint, operator string) Lease {
	for i := range cp.Leases {
		cp.Leases[i].Revoked = true
	}
	l := Lease{
		ID: newLeaseID(cp.TaskID), TaskID: cp.TaskID, Operator: operator,
		IssuedAt: e.now(), ExpiresAt: e.now().Add(e.LeaseTTL),
	}
	cp.Leases = append(cp.Leases, l)
	cp.LeaseID = l.ID
	e.addEvent(cp, "", EvLease, fmt.Sprintf("lease %s issued to %q; previous leases revoked", l.ID, operator))
	return l
}

// topoOrder returns node IDs in dependency order, or an error on cycles,
// duplicates or unknown dependencies.
func topoOrder(nodes []Node) ([]string, error) {
	byID := map[string]Node{}
	indeg := map[string]int{}
	for _, n := range nodes {
		if _, dup := byID[n.ID]; dup {
			return nil, fmt.Errorf("svc: duplicate node id %q", n.ID)
		}
		byID[n.ID] = n
	}
	for _, n := range nodes {
		for _, d := range n.DependsOn {
			if _, ok := byID[d]; !ok {
				return nil, fmt.Errorf("svc: node %q depends on unknown node %q", n.ID, d)
			}
			indeg[n.ID]++
		}
	}
	var ready []string
	for _, n := range nodes {
		if indeg[n.ID] == 0 {
			ready = append(ready, n.ID)
		}
	}
	sort.Strings(ready)
	var order []string
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		for _, n := range nodes {
			for _, d := range n.DependsOn {
				if d == id {
					indeg[n.ID]--
					if indeg[n.ID] == 0 {
						ready = append(ready, n.ID)
						sort.Strings(ready)
					}
				}
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, errors.New("svc: dependency cycle detected")
	}
	return order, nil
}
