package docindex

import (
	"path/filepath"
	"testing"
)

func TestMockImportOutOfOrder(t *testing.T) {
	ix := NewIndex()
	rep := NewImporter(ix, NewMockSource()).Import()
	// broken file fails, everything else lands despite the shuffled listing.
	if len(rep.Failed) != 1 || rep.Failed[0] != "broken" {
		t.Fatalf("expected only broken to fail, got %v", rep.Failed)
	}
	for _, id := range []string{"ch1", "ch2", "ch3", "ch4", "ch5"} {
		if _, ok := ix.Chapters[id]; !ok {
			t.Fatalf("expected %s accepted, report %+v", id, rep)
		}
	}
	if len(ix.Held) != 0 {
		t.Fatalf("held chapters should be resolved after retry: %v", ix.Held)
	}
}

func TestResumeFillsOnlyGaps(t *testing.T) {
	src := NewMockSource()
	ix := NewIndex()
	im := NewImporter(ix, src)
	// Simulate a partial earlier run: ch1 already parsed, do not roll it back.
	raw, _ := src.Fetch("ch1")
	ch, _ := parseFile(raw, src.Name())
	if err := ix.Submit(ch, testNow); err != nil {
		t.Fatal(err)
	}
	rep := im.Resume()
	if len(rep.Skipped) != 1 || rep.Skipped[0] != "ch1" {
		t.Fatalf("expected ch1 skipped, got %v", rep.Skipped)
	}
	if len(rep.Failed) != 1 {
		t.Fatalf("expected broken to fail again, got %v", rep.Failed)
	}
	if len(ix.Chapters) != 5 {
		t.Fatalf("expected 5 chapters after gap fill, got %d", len(ix.Chapters))
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "data"))
	ix := NewIndex()
	_ = ix.Submit(chap("a", 1), testNow)
	if err := store.SaveState(ix); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveManualOrder([]string{"a"}); err != nil {
		t.Fatal(err)
	}
	name, err := store.Snapshot(ix)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Chapters["a"]; !ok {
		t.Fatal("state not restored")
	}
	order, _ := store.LoadManualOrder()
	if len(order) != 1 || order[0] != "a" {
		t.Fatalf("manual order not restored: %v", order)
	}
	names, _ := store.Snapshots()
	if len(names) != 1 || names[0] != name {
		t.Fatalf("snapshots not listed: %v", names)
	}
}
