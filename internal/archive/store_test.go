package archive_test

import (
	"path/filepath"
	"testing"
	"time"

	"regionpolicy/internal/archive"
	"regionpolicy/internal/domain"
)

func TestSnapshotConflictAndInvalidationArchive(t *testing.T) {
	store, err := archive.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	snapshot := &domain.Snapshot{
		ID:                "snap-test-1",
		CreatedAt:         now,
		Kind:              domain.SnapshotRetrieve,
		Date:              "2026-12-06",
		PolicyID:          "p",
		Regions:           []string{"CN-SH"},
		Status:            domain.SnapshotAnswered,
		Answer:            "answer",
		MatchedVersionIDs: []string{"v1"},
		Validity:          domain.ValidityValid,
	}
	if err := store.SaveSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	metas, err := store.ListSnapshotMetas()
	if err != nil || len(metas) != 1 || metas[0].ID != snapshot.ID {
		t.Fatalf("metas=%+v err=%v", metas, err)
	}
	loaded, err := store.LoadSnapshot("snap-test-1")
	if err != nil || loaded.Answer != "answer" {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}

	conflict := &domain.Conflict{
		ID:         "CF-test",
		Type:       domain.ConflictOverlap,
		PolicyID:   "p",
		Status:     domain.ConflictOpen,
		DetectedAt: now,
		VersionIDs: []string{"a", "b"},
		Sources:    []domain.Source{{Name: "s1"}, {Name: "s2"}},
	}
	if err := store.SaveConflict(conflict); err != nil {
		t.Fatal(err)
	}
	conflicts, err := store.ListConflicts()
	if err != nil || len(conflicts) != 1 || conflicts[0].ID != "CF-test" {
		t.Fatalf("conflicts=%+v err=%v", conflicts, err)
	}

	invalid := domain.Invalidation{ID: "inv-1", At: now.Format(time.RFC3339), SnapshotID: snapshot.ID}
	if err := store.SaveInvalidation(invalid); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveInvalidation(invalid); err != nil {
		t.Fatal(err)
	}
	records, err := store.ListInvalidations()
	if err != nil || len(records) != 1 {
		t.Fatalf("invalidations=%+v err=%v", records, err)
	}

	if _, err := store.LoadSnapshot("../etc/passwd"); err == nil {
		t.Fatal("path traversal snapshot ID must be rejected")
	}
	if _, err := store.LoadConflict(filepath.Join("..", "x")); err == nil {
		t.Fatal("path traversal conflict ID must be rejected")
	}
}

func TestPolicyStateRoundTrip(t *testing.T) {
	store, err := archive.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	policy := domain.Policy{ID: "p", Name: "制度", Versions: []domain.Version{{ID: "v1"}}}
	if err := store.SavePolicyState(policy); err != nil {
		t.Fatal(err)
	}
	loaded, exists, err := store.LoadPolicyState()
	if err != nil || !exists || loaded.ID != "p" || len(loaded.Versions) != 1 {
		t.Fatalf("loaded=%+v exists=%v err=%v", loaded, exists, err)
	}
}
