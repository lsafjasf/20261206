package service

import (
	"context"
	"path/filepath"
	"testing"

	"tooltrace/internal/cache"
	"tooltrace/internal/provenance"
	"tooltrace/internal/tool"
)

func newTestService(t *testing.T, failKeys ...string) (*Service, *provenance.Store) {
	t.Helper()
	dir := t.TempDir()
	origin := tool.NewMock("search", "3.2.0", "source-primary", failKeys...)
	primary := tool.NewProxy("edge-proxy", "1.4.1", "source-proxy", origin)
	fallback := tool.NewDegraded("search-legacy", "2.9.7", "source-fallback")

	store := provenance.NewStore(filepath.Join(dir, "lineage.json"))
	diskCache, err := cache.New(filepath.Join(dir, "cache"), 8, nil)
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	return New(primary, fallback, diskCache, store), store
}

func TestCacheHitRetainsOriginalSourceAndChain(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	q := Query{ToolName: "search", Params: map[string]any{"q": "widget"}}

	first, err := svc.Query(ctx, q)
	if err != nil {
		t.Fatalf("first query: %v", err)
	}
	if first.CacheHit {
		t.Fatal("first query must not be a cache hit")
	}

	second, err := svc.Query(ctx, q)
	if err != nil {
		t.Fatalf("second query: %v", err)
	}
	if !second.CacheHit {
		t.Fatal("identical query must be served from cache")
	}
	if second.SourceID != "source-primary" {
		t.Fatalf("cache hit lost original source: %s", second.SourceID)
	}
	if second.Evidence.ToolVersion != "3.2.0" || second.Evidence.CachePath == "" {
		t.Fatal("cache hit dropped version or cache path")
	}
	if len(second.Evidence.Chain) != 2 ||
		second.Evidence.Chain[0].Stage != tool.KindOrigin ||
		second.Evidence.Chain[1].Stage != tool.KindProxy {
		t.Fatalf("cache hit did not preserve full delivery chain: %+v", second.Evidence.Chain)
	}
}

func TestFallbackMarksVersions(t *testing.T) {
	svc, _ := newTestService(t, "broken")
	result, err := svc.Query(context.Background(), Query{
		ToolName: "search",
		Params:   map[string]any{"q": "broken"},
	})
	if err != nil {
		t.Fatalf("fallback query: %v", err)
	}
	if !result.Degraded {
		t.Fatal("fallback result must be marked degraded")
	}
	if result.SourceID != "source-fallback" {
		t.Fatalf("expected fallback source, got %s", result.SourceID)
	}
	if result.Evidence.ToolVersion != "2.9.7" {
		t.Fatalf("degraded result must carry actual version, got %s", result.Evidence.ToolVersion)
	}
	if result.Evidence.OriginalVersion != "1.4.1" {
		t.Fatalf("expected original version 1.4.1, got %q", result.Evidence.OriginalVersion)
	}
}

func TestForceDegradedUsesFallbackVersion(t *testing.T) {
	svc, _ := newTestService(t)
	result, err := svc.Query(context.Background(), Query{
		ToolName:      "search",
		Params:        map[string]any{"q": "widget"},
		ForceDegraded: true,
	})
	if err != nil {
		t.Fatalf("force degraded: %v", err)
	}
	if !result.Degraded || result.Evidence.ToolVersion != "2.9.7" {
		t.Fatalf("forced degradation not annotated correctly: %+v", result.Evidence)
	}
}
