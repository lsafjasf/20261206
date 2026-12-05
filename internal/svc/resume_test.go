package svc

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Resume requires exact target re-confirmation, invalidates the old lease,
// rejects late subtask results on it, and records the operator.
func TestResumeRevalidatesTargetsAndLease(t *testing.T) {
	ex, perms, store, gate := newFixture(t)
	gate.OnDispatch = func(n Node) {
		if n.ID == "r1" {
			_, _ = perms.Revoke(ScopeFSWrite, "alice")
		}
	}
	saveTask(t, store, &Task{ID: "t2", Nodes: []Node{
		{ID: "r1", Kind: NodeRead, Scope: ScopeFSRead, Targets: []string{"in.txt"}},
		{ID: "w1", Kind: NodeWrite, Scope: ScopeFSWrite, Targets: []string{"out.txt"}, DependsOn: []string{"r1"}},
	}})
	cp, err := ex.Run(context.Background(), "t2", "alice")
	if err != nil {
		t.Fatal(err)
	}
	oldLease := cp.LeaseID
	if oldLease == "" {
		t.Fatal("expected a lease after run")
	}

	// Wrong target confirmation is rejected.
	if _, err := ex.Resume("t2", "bob", []string{"wrong.txt"}); !errors.Is(err, ErrTargetMismatch) {
		t.Fatalf("resume with wrong targets: err = %v, want ErrTargetMismatch", err)
	}
	// Correct confirmation issues a new lease and revokes the old one.
	lease, err := ex.Resume("t2", "bob", []string{"out.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if lease.ID == oldLease {
		t.Fatal("resume must issue a fresh lease")
	}
	if ex.Valid(oldLease) {
		t.Fatal("old lease must be invalid after resume")
	}
	if !ex.Valid(lease.ID) {
		t.Fatal("new lease must be valid")
	}
	// A late subtask result on the old lease is invalidated.
	err = ex.SubmitResult("t2", Result{NodeID: "w1", LeaseID: oldLease, Output: "stale"})
	if !errors.Is(err, ErrLateResult) {
		t.Fatalf("late result: err = %v, want ErrLateResult", err)
	}
	// Re-grant and re-run: the re-confirmed write now completes.
	gate.OnDispatch = nil
	gate.Responses = map[string]string{"w1": "written"}
	if _, err := perms.Grant(ScopeFSWrite, "bob"); err != nil {
		t.Fatal(err)
	}
	cp, err = ex.Run(context.Background(), "t2", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if got := cp.Nodes["w1"].State; got != NodeDone {
		t.Fatalf("w1 = %s, want done after resume+regrant", got)
	}
	// Operators are recorded in the audit log.
	entries, err := store.Audit()
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, e := range entries {
		ops = append(ops, e.Operator+":"+e.Action)
	}
	joined := strings.Join(ops, ";")
	for _, want := range []string{"alice:revoke", "bob:resume", "bob:grant"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("audit %q missing %q", joined, want)
		}
	}
}

// A write whose result lands after its scope was revoked is invalidated.
func TestInFlightWriteInvalidated(t *testing.T) {
	ex, perms, store, gate := newFixture(t)
	gate.Responses = map[string]string{"w1": "written-anyway"}
	gate.OnDispatch = func(n Node) {
		if n.ID == "w1" {
			_, _ = perms.Revoke(ScopeFSWrite, "alice")
		}
	}
	saveTask(t, store, &Task{ID: "t3", Nodes: []Node{
		{ID: "w1", Kind: NodeWrite, Scope: ScopeFSWrite, Targets: []string{"out.txt"}},
	}})
	cp, err := ex.Run(context.Background(), "t3", "alice")
	if err != nil {
		t.Fatal(err)
	}
	rec := cp.Nodes["w1"]
	if rec.State != NodeCancelled {
		t.Fatalf("w1 = %s, want cancelled (in-flight write invalidated)", rec.State)
	}
	if rec.Result != "" {
		t.Fatalf("w1 result %q must not be recorded", rec.Result)
	}
}

// Replay marks blocked nodes and lists permitted alternative providers.
func TestReplayAlternatives(t *testing.T) {
	ex, perms, store, gate := newFixture(t)
	_ = gate
	if _, err := perms.Revoke(ScopeFSRead, "alice"); err != nil {
		t.Fatal(err)
	}
	saveTask(t, store, &Task{ID: "t4", Nodes: []Node{
		{ID: "a1", Kind: NodeRead, Scope: ScopeFSRead, Provides: "cfg", Targets: []string{"cfg.json"}},
		{ID: "a2", Kind: NodeRead, Scope: ScopeNetFetch, Provides: "cfg"},
	}})
	if _, err := ex.Run(context.Background(), "t4", "alice"); err != nil {
		t.Fatal(err)
	}
	task, err := store.LoadTask("t4")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := store.LoadCheckpoint("t4", task)
	if err != nil {
		t.Fatal(err)
	}
	rep := BuildReplay(task, cp, perms)
	if len(rep.Blocked) != 1 || rep.Blocked[0].NodeID != "a1" {
		t.Fatalf("blocked = %+v, want exactly a1", rep.Blocked)
	}
	alts := rep.Blocked[0].Alternatives
	if len(alts) != 2 {
		t.Fatalf("alternatives = %+v, want provider + re-grant fallback", alts)
	}
	if alts[0].Via[0] != "a2" || alts[0].Scope != ScopeNetFetch {
		t.Fatalf("alternative[0] = %+v, want via a2 under net:fetch", alts[0])
	}
}
