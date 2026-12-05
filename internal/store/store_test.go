package store_test

import (
	"errors"
	"testing"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/store"
)

func TestArchiveRoundTrip(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc := domain.ArchiveDocument{
		SchemaVersion:  "1",
		UpdatedAt:      time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
		RewriteRecords: []domain.ArchiveRecord{},
		Selections:     []domain.Selection{},
		Invalidations:  []domain.Invalidation{},
	}
	if err := st.SaveArchive(doc); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadArchive()
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != "1" || !got.UpdatedAt.Equal(doc.UpdatedAt) {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestSnapshotAndRecallRoundTrip(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := domain.SnapshotRecord{
		Snapshot: domain.QuerySnapshot{ID: "snap-1", Digest: "digest"},
		Status:   domain.SnapshotReady,
	}
	if err := st.SaveSnapshot(record); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadSnapshot("snap-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Snapshot.ID != "snap-1" {
		t.Fatalf("snapshot id = %q", loaded.Snapshot.ID)
	}
	group := domain.RecallGroup{SnapshotID: "snap-1", MergeMode: "per_source"}
	if err := st.SaveRecall(group); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadRecall("snap-1"); err != nil {
		t.Fatal(err)
	}
}

func TestUnsafeIDRejectedAndMissingReported(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSnapshot(domain.SnapshotRecord{
		Snapshot: domain.QuerySnapshot{ID: "../escape"},
	}); err == nil {
		t.Fatal("unsafe snapshot id accepted")
	}
	_, err = st.LoadSnapshot("missing")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing snapshot error = %v", err)
	}
}
