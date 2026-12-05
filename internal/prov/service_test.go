package prov

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newSvc(t *testing.T) *Service {
	t.Helper()
	st, err := OpenStore(t.TempDir(), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(st)
}

func TestNoSilentReplace(t *testing.T) {
	svc := newSvc(t)
	if _, err := svc.RegisterArtifact("a", 1, []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RegisterArtifact("a", 1, []byte("v1")); err != nil {
		t.Fatalf("same content same version should be a no-op: %v", err)
	}
	if _, err := svc.RegisterArtifact("a", 1, []byte("changed")); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}
	if _, err := svc.RegisterArtifact("a", 2, []byte("v1")); err != nil {
		t.Fatal(err)
	}
	rels, err := svc.RelationsReport()
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 1 || rels[0].Kind != "supersedes" || rels[0].From != 1 || rels[0].To != 2 {
		t.Fatalf("unexpected relations: %+v", rels)
	}
}

func TestDeleteGuardedByActiveTask(t *testing.T) {
	svc := newSvc(t)
	svc.RegisterArtifact("tmp", 1, []byte("x"))
	svc.RegisterTask(Task{ID: "t1", Active: true, DependsOn: []ArtifactRef{{ArtifactID: "tmp", Version: 1}}})
	if err := svc.DeleteArtifact("tmp", 1); !errors.Is(err, ErrTaskDependency) {
		t.Fatalf("expected ErrTaskDependency, got %v", err)
	}
	svc.RegisterTask(Task{ID: "t1", Active: false})
	if err := svc.DeleteArtifact("tmp", 1); err != nil {
		t.Fatalf("delete after task finished: %v", err)
	}
}

func TestReplayIssuesNewReceiptPerVersion(t *testing.T) {
	svc := newSvc(t)
	svc.RegisterArtifact("sample", 1, []byte("same"))
	ex, err := svc.RecordExecution("task", []ArtifactRef{{ArtifactID: "sample", Version: 1, Role: "input"}}, &Evidence{Runner: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	r1, err := svc.Replay(ex.ID, "sample", 1, []byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.Replay(ex.ID, "sample", 2, []byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	if r1.ID == r2.ID {
		t.Fatal("identical content under different versions must yield distinct receipts")
	}
	if r1.SHA256 != r2.SHA256 {
		t.Fatal("same content should hash identically")
	}
}

func TestMissingEvidenceReport(t *testing.T) {
	svc := newSvc(t)
	dir := svc.st.root
	svc.RegisterArtifact("a", 1, []byte("x"))
	if _, err := svc.RecordExecution("task", []ArtifactRef{{ArtifactID: "a", Version: 1, Role: "input"}}, nil); err != nil {
		t.Fatal(err)
	}
	missing, err := svc.MissingEvidence()
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0].Reason != "execution has no run evidence" {
		t.Fatalf("unexpected missing evidence: %+v", missing)
	}
	info, err := os.Stat(filepath.Join(dir, "missing_evidence.json"))
	if err != nil {
		t.Fatal("report file not written:", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("report permission = %o, want 600", info.Mode().Perm())
	}
}

func TestResumableOperation(t *testing.T) {
	svc := newSvc(t)
	op, _ := svc.StartOperation("gc", 5)
	op, _ = svc.Resume(op.ID, 2)
	if op.Done != 2 || op.Status != "running" || op.Checkpoint == "" {
		t.Fatalf("unexpected op state: %+v", op)
	}
	st2, err := OpenStore(svc.st.root, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(st2)
	op, err = svc2.Resume(op.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != "completed" || op.Done != 5 {
		t.Fatalf("expected completion, got %+v", op)
	}
}

func TestSnapshotPersistsJSON(t *testing.T) {
	svc := newSvc(t)
	svc.RegisterArtifact("a", 1, []byte("x"))
	snap, err := svc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(svc.st.root, "snapshot_"+snap.ID+".json")); err != nil {
		t.Fatal("snapshot file not written:", err)
	}
	if len(snap.Artifacts) != 1 {
		t.Fatalf("snapshot artifacts = %d, want 1", len(snap.Artifacts))
	}
}
