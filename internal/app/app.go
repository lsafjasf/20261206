// Package app wires the mock tools, cache, lineage store and service into a
// runnable application used by both the HTTP server and the demo command.
package app

import (
	"path/filepath"
	"time"

	"tooltrace/internal/cache"
	"tooltrace/internal/provenance"
	"tooltrace/internal/service"
	"tooltrace/internal/tool"
)

// Paths collects the on-disk locations of an application instance.
type Paths struct {
	Root     string
	CacheDir string
	Lineage  string
}

func ResolvePaths(root string) Paths {
	return Paths{
		Root:     root,
		CacheDir: filepath.Join(root, "cache"),
		Lineage:  filepath.Join(root, "lineage.json"),
	}
}

// Build creates a fully wired service. failKeys make the primary tool error
// so the fallback chain can be exercised in a deterministic way.
func Build(paths Paths, maxCacheItems int, failKeys ...string) (*service.Service, *provenance.Store, error) {
	primaryOrigin := tool.NewMock("search", "3.2.0", "source-primary",
		append([]string{"broken"}, failKeys...)...)
	primary := tool.NewProxy("edge-proxy", "1.4.1", "source-proxy", primaryOrigin)
	fallback := tool.NewDegraded("search-legacy", "2.9.7", "source-fallback")

	store := provenance.NewStore(paths.Lineage)
	if err := store.Load(); err != nil {
		return nil, nil, err
	}

	diskCache, err := cache.New(paths.CacheDir, maxCacheItems, func(env provenance.Envelope, reason string) {
		store.RecordEviction(provenance.Eviction{
			CachePath: env.Provenance.CachePath,
			ResultID:  env.ID,
			Reason:    reason,
			EvictedAt: time.Now().UTC().Format(time.RFC3339Nano),
		})
	})
	if err != nil {
		return nil, nil, err
	}

	return service.New(primary, fallback, diskCache, store), store, nil
}

// ConflictTools returns two distinct origins that emit byte-identical
// content for the same query, the local conflict sample for provenance.
func ConflictTools() (tool.Tool, tool.Tool) {
	first := tool.NewMock("search", "3.2.0", "source-alpha")
	second := tool.NewMock("search", "3.2.0", "source-beta")
	return first, second
}
