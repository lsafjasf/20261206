package provenance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func sampleRelation(id, source string) Relation {
	return Relation{
		ResultID:      id,
		SourceID:      source,
		ToolVersion:   "1.0.0",
		ContentDigest: "sha256:abc",
		CachePath:     filepath.Join("cache", id+".json"),
		FirstSeen:     "2026-12-06T00:00:00Z",
	}
}

func TestUpsertRelationDeduplicates(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "lineage.json"))
	store.UpsertRelation(sampleRelation("r1", "s1"))
	store.UpsertRelation(sampleRelation("r1", "s1"))

	snapshot := store.Snapshot()
	if len(snapshot.Relations) != 1 {
		t.Fatalf("expected 1 relation after duplicate upsert, got %d", len(snapshot.Relations))
	}
	if !store.RegisterHit(snapshot.Relations[0].CachePath) {
		t.Fatal("hit registration failed for known cache path")
	}
	if got := store.Snapshot().Relations[0].Hits; got != 1 {
		t.Fatalf("expected 1 hit, got %d", got)
	}
}

func TestEvictionDeduplicatesAndDropsPathIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lineage.json")
	store := NewStore(path)
	rel := sampleRelation("r1", "s1")
	store.UpsertRelation(rel)

	eviction := Eviction{CachePath: rel.CachePath, ResultID: "r1", Reason: "lru-capacity", EvictedAt: "now"}
	store.RecordEviction(eviction)
	store.RecordEviction(eviction)

	snapshot := store.Snapshot()
	if len(snapshot.Evictions) != 1 {
		t.Fatalf("expected 1 deduplicated eviction, got %d", len(snapshot.Evictions))
	}
	if len(snapshot.Relations) != 1 {
		t.Fatal("historical relation must be retained after eviction")
	}
	if store.RegisterHit(rel.CachePath) {
		t.Fatal("evicted cache path must no longer resolve to a relation")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "lineage.json")
	store := NewStore(path)
	store.UpsertRelation(sampleRelation("r1", "s1"))
	store.UpsertRelation(sampleRelation("r2", "s2"))
	store.RecordEviction(Eviction{CachePath: "cache/r1.json", ResultID: "r1", Reason: "manual", EvictedAt: "now"})
	if err := store.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	var onDisk Snapshot
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(onDisk.Relations) != 2 || len(onDisk.Evictions) != 1 {
		t.Fatalf("unexpected persisted counts: %+v", onDisk)
	}

	reloaded := NewStore(path)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := len(reloaded.Snapshot().Relations); got != 2 {
		t.Fatalf("expected 2 relations after reload, got %d", got)
	}
	if _, ok := reloaded.RelationAt("cache/r2.json"); !ok {
		t.Fatal("reloaded store lost path index for live relation")
	}
}
