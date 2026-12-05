package guard

import (
	"testing"
	"time"
)

func TestCheckPermissionLeaseAndHolder(t *testing.T) {
	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	gd := New(func() time.Time { return now })
	gd.Grant("alice", "task.recover")
	gd.PutLease(Lease{Resource: "res-1", Holder: "alice", ExpiresAt: now.Add(time.Minute)})

	if err := gd.Check("alice", "task.recover", "res-1"); err != nil {
		t.Fatalf("valid lease and permission should pass: %v", err)
	}

	if err := gd.Check("bob", "task.recover", "res-1"); err == nil {
		t.Fatal("missing permission must be rejected")
	}

	gd.Grant("bob", "task.recover")
	if err := gd.Check("bob", "task.recover", "res-1"); err == nil {
		t.Fatal("holder mismatch must be rejected")
	}

	gd.PutLease(Lease{Resource: "res-1", Holder: "alice", ExpiresAt: now.Add(-time.Second)})
	if err := gd.Check("alice", "task.recover", "res-1"); err == nil {
		t.Fatal("expired lease must be rejected")
	}

	gd.RevokeLease("res-1")
	err := gd.Check("alice", "task.recover", "res-1")
	if err == nil {
		t.Fatal("missing lease must be rejected")
	}
	if ce, ok := AsCheckError(err); !ok || ce.Reason == "" {
		t.Fatal("rejection should carry a traceable reason")
	}
}

func TestAuthorizeIgnoresLeases(t *testing.T) {
	now := time.Now()
	gd := New(func() time.Time { return now })
	if err := gd.Authorize("alice", "case.own"); err == nil {
		t.Fatal("ungranted action must be rejected")
	}
	gd.Grant("alice", "case.own")
	if err := gd.Authorize("alice", "case.own"); err != nil {
		t.Fatalf("permission grant should pass without lease: %v", err)
	}
}
