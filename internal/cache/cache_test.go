package cache

import (
	"testing"

	"tooltrace/internal/provenance"
)

func TestLRUEvictsOldestAndFiresHook(t *testing.T) {
	var evicted []string
	diskCache, err := New(t.TempDir(), 2, func(env provenance.Envelope, reason string) {
		evicted = append(evicted, env.ID+":"+reason)
	})
	if err != nil {
		t.Fatalf("new cache: %v", err)
	}

	for _, id := range []string{"r1", "r2", "r3"} {
		if err := diskCache.Put(provenance.Envelope{ID: id, SourceID: "s"}); err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
	}
	if diskCache.Len() != 2 {
		t.Fatalf("expected capacity 2, got %d", diskCache.Len())
	}
	if _, ok := diskCache.Get("r1"); ok {
		t.Fatal("oldest entry should have been evicted")
	}
	if len(evicted) != 1 || evicted[0] != "r1:lru-capacity" {
		t.Fatalf("unexpected eviction hook output: %v", evicted)
	}
}

func TestGetByKeyPreservesEnvelopeProvenance(t *testing.T) {
	diskCache, err := New(t.TempDir(), 4, nil)
	if err != nil {
		t.Fatalf("new cache: %v", err)
	}
	envelope := provenance.Envelope{
		ID:       "r1",
		SourceID: "source-primary",
		Provenance: provenance.Evidence{
			ToolVersion: "3.2.0",
			CachePath:   diskCache.PathFor("r1"),
		},
	}
	if err := diskCache.Put(envelope); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := diskCache.PutKey("call-key", "r1"); err != nil {
		t.Fatalf("put key: %v", err)
	}

	got, ok := diskCache.GetByKey("call-key")
	if !ok {
		t.Fatal("key lookup missed stored envelope")
	}
	if got.SourceID != "source-primary" || got.Provenance.ToolVersion != "3.2.0" {
		t.Fatalf("cached envelope lost provenance: %+v", got)
	}
}
