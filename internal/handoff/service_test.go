package handoff

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

var (
	oldExec = Executor{ID: "agent-a", Session: "sess-a", Name: "Old"}
	newExec = Executor{ID: "agent-b", Session: "sess-b", Name: "New"}
	other   = Executor{ID: "agent-c", Session: "sess-c", Name: "Other"}

	t0 = time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
)

type fixture struct {
	svc       *Service
	store     *FileStore
	transport *MockTransport
	clock     *FakeClock
	ctx       context.Context
}

func newFixture(t *testing.T, ttl time.Duration) *fixture {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	clock := NewFakeClock(t0)
	transport := NewMockTransport()
	svc := NewService(store,
		WithClock(clock),
		WithTransport(transport),
		WithLeaseTTL(ttl),
	)
	svc.RegisterSideEffect("notify", func(ctx context.Context, key string) (string, error) {
		return "notified:" + key, nil
	})
	return &fixture{
		svc:       svc,
		store:     store,
		transport: transport,
		clock:     clock,
		ctx:       context.Background(),
	}
}

func seedTask(t *testing.T, f *fixture, id string) *Task {
	t.Helper()
	task, err := f.svc.CreateTask(f.ctx, CreateTaskInput{
		ID:    id,
		Title: "migrate me",
		Owner: oldExec,
		Drafts: []Draft{
			{ID: "d1", Title: "plan", Content: "v1", Updated: t0},
		},
		Attachments: []Attachment{
			{ID: "a1", Name: "spec.pdf", URI: "s3://x/spec.pdf", SHA256: "abc"},
		},
		Approvals: []ApprovalAction{
			{ID: "ap1", Kind: "deploy", Status: "pending", Requested: t0},
		},
		Goals: []Goal{
			{ID: "g1", Description: "finish migration", Done: false, Updated: t0},
			{ID: "g2", Description: "write docs", Done: true, Updated: t0},
		},
		MemoryRefs: []MemoryRef{
			{ID: "m1", Store: "redis", Key: "ctx:42", Digest: "deadbeef", Referenced: t0},
		},
		Checkpoints: []Checkpoint{
			{ID: "c1", Name: "import", Offset: 12, Updated: t0},
		},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return task
}

func TestHandoffMigratesEverythingAndFreezesSnapshot(t *testing.T) {
	f := newFixture(t, time.Minute)
	seedTask(t, f, "task1")

	pkg, err := f.svc.InitiateHandoff(f.ctx, InitiateHandoffInput{
		TaskID: "task1", From: oldExec, To: newExec, Reason: "rotation",
	})
	if err != nil {
		t.Fatalf("initiate: %v", err)
	}
	if pkg.Status != "delivered" {
		t.Fatalf("status = %s, want delivered", pkg.Status)
	}
	if len(pkg.Drafts) != 1 || len(pkg.Attachments) != 1 || len(pkg.Approvals) != 1 {
		t.Fatalf("migration incomplete: %+v", pkg)
	}
	if pkg.Approvals[0].Status != "pending" {
		t.Fatalf("pending approval must migrate, got %s", pkg.Approvals[0].Status)
	}
	// Snapshot preserves old goal/memory/checkpoint values verbatim.
	if len(pkg.Snapshot.Goals) != 2 || pkg.Snapshot.Goals[0].Description != "finish migration" {
		t.Fatalf("goals not frozen: %+v", pkg.Snapshot.Goals)
	}
	if pkg.Snapshot.MemoryRefs[0].Key != "ctx:42" || pkg.Snapshot.Checkpoints[0].Offset != 12 {
		t.Fatalf("memory/checkpoint not frozen: %+v", pkg.Snapshot)
	}
	// Unfinished items exclude the completed goal.
	if len(pkg.Unfinished) != 3 {
		t.Fatalf("unfinished = %v, want 3 items", pkg.Unfinished)
	}
	if !contains(pkg.Unfinished, "goal:g1") || contains(pkg.Unfinished, "goal:g2") {
		t.Fatalf("unfinished items wrong: %v", pkg.Unfinished)
	}
	if !pkg.Lease.Valid(newExec, f.clock.Now()) || pkg.Lease.Valid(other, f.clock.Now()) {
		t.Fatalf("lease holder check failed: %+v", pkg.Lease)
	}

	// The package must exist as an independent JSON snapshot file.
	fromDisk, err := f.store.GetHandoff(f.ctx, pkg.ID)
	if err != nil {
		t.Fatalf("get handoff: %v", err)
	}
	if fromDisk.Snapshot.MemoryRefs[0].Digest != "deadbeef" {
		t.Fatalf("handoff snapshot not persisted")
	}
}

func contains(haystack []string, needle string) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}
