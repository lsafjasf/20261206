package model

import (
	"errors"
	"testing"
	"time"
)

func TestReleaseRollbackAndRetention(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) }
	r := NewRegistry(clock)

	if got := r.Active().Name; got != "sentinel-v2" {
		t.Fatalf("default active = %s, want sentinel-v2", got)
	}
	v3, err := r.Release("sentinel-v3", "cross-lingual simhash")
	if err != nil {
		t.Fatal(err)
	}
	if r.Active().Name != v3.Name {
		t.Fatal("release must promote the new version to active")
	}

	if err := r.Rollback("sentinel-v1"); err != nil {
		t.Fatal(err)
	}
	if r.Active().Name != "sentinel-v1" {
		t.Fatal("rollback did not switch active model")
	}

	versions := r.List()
	if len(versions) != 3 {
		t.Fatalf("old versions must be retained, got %d entries", len(versions))
	}
	if err := r.Rollback("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
