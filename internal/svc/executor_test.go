package svc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newFixture(t *testing.T) (*Executor, *PermissionStore, *Store, *MockGateway) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	perms, err := LoadPermissions(filepath.Join(dir, "permissions.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Scope{ScopeFSRead, ScopeFSWrite, ScopeNetFetch} {
		if _, err := perms.Grant(s, "bootstrap"); err != nil {
			t.Fatal(err)
		}
	}
	ex := NewExecutor(perms, store, nil)
	gate := &MockGateway{Perms: perms, Leases: ex, Responses: map[string]string{}}
	ex.Gate = gate
	perms.OnChange = func(c PermChange) {
		_ = store.AppendAudit(AuditEntry{At: c.At, Operator: c.Operator, Action: c.Action, Scope: c.Scope})
	}
	return ex, perms, store, gate
}

func saveTask(t *testing.T, store *Store, task *Task) {
	t.Helper()
	if err := store.SaveTask(task); err != nil {
		t.Fatal(err)
	}
}

// Mid-execution revocation: an approved in-flight read finishes, the two
// unstarted writes are cancelled immediately.
func TestRevokeMidFlight(t *testing.T) {
	ex, perms, store, gate := newFixture(t)
	gate.Responses = map[string]string{"r1": "data-bytes"}
	gate.OnDispatch = func(n Node) {
		if n.ID == "r1" {
			// Revoke the read scope while r1 is in flight, and the write
			// scope before w1/w2 start.
			if _, err := perms.Revoke(ScopeFSRead, "alice"); err != nil {
				t.Errorf("revoke read: %v", err)
			}
			if _, err := perms.Revoke(ScopeFSWrite, "alice"); err != nil {
				t.Errorf("revoke: %v", err)
			}
		}
	}
	saveTask(t, store, &Task{ID: "t1", Nodes: []Node{
		{ID: "r1", Kind: NodeRead, Scope: ScopeFSRead, Provides: "data", Targets: []string{"in.txt"}},
		{ID: "w1", Kind: NodeWrite, Scope: ScopeFSWrite, Targets: []string{"out.txt"}, DependsOn: []string{"r1"}},
		{ID: "w2", Kind: NodeWrite, Scope: ScopeFSWrite, Targets: []string{"log.txt"}, DependsOn: []string{"r1"}},
	}})

	cp, err := ex.Run(context.Background(), "t1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got := cp.Nodes["r1"].State; got != NodeDone {
		t.Fatalf("r1 = %s, want done (approved read may finish)", got)
	}
	if !strings.Contains(cp.Nodes["r1"].Reason, "after revocation") {
		t.Fatalf("r1 reason = %q, want post-revocation completion note", cp.Nodes["r1"].Reason)
	}
	for _, id := range []string{"w1", "w2"} {
		if got := cp.Nodes[id].State; got != NodeCancelled {
			t.Fatalf("%s = %s, want cancelled (unstarted write)", id, got)
		}
	}
	// The writes were cancelled before dispatch: the gateway never saw them.
	for _, c := range gate.Calls {
		if c == "w1" || c == "w2" {
			t.Fatalf("gateway dispatched cancelled write %s", c)
		}
	}
	// Checkpoint and permission snapshot must be persisted as JSON.
	for _, f := range []string{"checkpoints/t1.json", "permissions.json"} {
		if _, err := os.Stat(filepath.Join(store.dir, f)); err != nil {
			t.Fatalf("expected persisted %s: %v", f, err)
		}
	}
	snap := perms.Snapshot()
	last := snap.History[len(snap.History)-1]
	if last.Action != "revoke" || last.Operator != "alice" {
		t.Fatalf("snapshot history last = %+v, want revoke by alice", last)
	}
}

// A mocked tool response can never bypass a revocation already in effect.
func TestMockCannotBypassRevocation(t *testing.T) {
	ex, perms, _, gate := newFixture(t)
	if _, err := perms.Revoke(ScopeFSWrite, "alice"); err != nil {
		t.Fatal(err)
	}
	gate.Responses = map[string]string{"w1": "forged-success"}
	n := Node{ID: "w1", Kind: NodeWrite, Scope: ScopeFSWrite}
	a := Approval{ID: "appr-x", NodeID: "w1", LeaseID: "lease-fake", Kind: NodeWrite, Scope: ScopeFSWrite}
	if _, err := gate.Dispatch(context.Background(), a, n); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("forged lease: err = %v, want ErrLeaseInvalid", err)
	}
	// Even with a structurally valid approval, the revoked scope is refused.
	a.LeaseID = issueTestLease(t, ex, "t9")
	if _, err := gate.Dispatch(context.Background(), a, n); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked scope: err = %v, want ErrRevoked", err)
	}
}

func issueTestLease(t *testing.T, ex *Executor, id string) string {
	t.Helper()
	task := &Task{ID: id, Nodes: []Node{{ID: "n1", Kind: NodeRead, Scope: ScopeFSRead}}}
	if err := ex.Store.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	cp, err := ex.Store.LoadCheckpoint(id, task)
	if err != nil {
		t.Fatal(err)
	}
	l := ex.issueLease(cp, "test")
	if err := ex.Store.SaveCheckpoint(cp); err != nil {
		t.Fatal(err)
	}
	return l.ID
}
