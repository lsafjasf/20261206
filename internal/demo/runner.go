// Package demo runs a deterministic end-to-end scenario and independently
// verifies the persisted lineage state against the observed responses.
package demo

import (
	"context"
	"fmt"

	"tooltrace/internal/app"
	"tooltrace/internal/provenance"
	"tooltrace/internal/service"
	"tooltrace/internal/tool"
)

// Observed collects every response produced during the scenario.
type Observed struct {
	First     service.Result
	CacheHit  service.Result
	FirstAlt  service.Result
	SecondAlt service.Result
	Degraded  service.Result
	EvictedID string
}

// Run executes the full scenario against a fresh service rooted at root.
func Run(root string, maxCacheItems int) (Observed, *provenance.Store, error) {
	paths := app.ResolvePaths(root)
	svc, store, err := app.Build(paths, maxCacheItems, "broken")
	if err != nil {
		return Observed{}, nil, err
	}
	ctx := context.Background()
	var observed Observed

	// 1. Fresh result through proxy -> origin.
	observed.First, err = svc.Query(ctx, service.Query{
		ToolName: "search",
		Params:   map[string]any{"q": "widget"},
	})
	if err != nil {
		return observed, nil, fmt.Errorf("first query: %w", err)
	}

	// 2. Identical query must hit the cache and keep the original source.
	observed.CacheHit, err = svc.Query(ctx, service.Query{
		ToolName: "search",
		Params:   map[string]any{"q": "widget"},
	})
	if err != nil {
		return observed, nil, fmt.Errorf("cache-hit query: %w", err)
	}

	// 3. Conflict sample: same content, two distinct sources.
	alpha, beta := app.ConflictTools()
	observed.FirstAlt, observed.SecondAlt, err = runConflict(ctx, svc, alpha, beta)
	if err != nil {
		return observed, nil, err
	}

	// 4. Primary failure forces the degraded tool, which must carry versions.
	observed.Degraded, err = svc.Query(ctx, service.Query{
		ToolName: "search",
		Params:   map[string]any{"q": "broken"},
	})
	if err != nil {
		return observed, nil, fmt.Errorf("degraded query: %w", err)
	}

	// 5. Fill the cache past capacity to trigger an LRU eviction.
	if err := fillUntilEvict(ctx, svc, maxCacheItems); err != nil {
		return observed, nil, err
	}
	observed.EvictedID = observed.First.ID

	if err := svc.SaveLineage(); err != nil {
		return observed, nil, err
	}
	return observed, store, nil
}

func runConflict(ctx context.Context, svc *service.Service, alpha, beta tool.Tool) (service.Result, service.Result, error) {
	params := map[string]any{"q": "conflict-key"}

	alphaOut, err := alpha.Call(ctx, params)
	if err != nil {
		return service.Result{}, service.Result{}, fmt.Errorf("conflict alpha: %w", err)
	}
	betaOut, err := beta.Call(ctx, params)
	if err != nil {
		return service.Result{}, service.Result{}, fmt.Errorf("conflict beta: %w", err)
	}

	first := service.Result{
		ID:       "conflict:" + alphaOut.Hops[0].SourceID,
		Content:  alphaOut.Content,
		SourceID: alphaOut.Hops[0].SourceID,
		Evidence: provenance.Evidence{
			ContentDigest: mustDigest(alphaOut.Content),
			Chain:         alphaOut.Hops,
		},
	}
	second := service.Result{
		ID:       "conflict:" + betaOut.Hops[0].SourceID,
		Content:  betaOut.Content,
		SourceID: betaOut.Hops[0].SourceID,
		Evidence: provenance.Evidence{
			ContentDigest: mustDigest(betaOut.Content),
			Chain:         betaOut.Hops,
		},
	}
	return first, second, nil
}

func fillUntilEvict(ctx context.Context, svc *service.Service, maxItems int) error {
	for i := 0; i < maxItems+2; i++ {
		query := fmt.Sprintf("filler-%d", i)
		if _, err := svc.Query(ctx, service.Query{
			ToolName: "search",
			Params:   map[string]any{"q": query},
		}); err != nil {
			return fmt.Errorf("fill query %s: %w", query, err)
		}
	}
	return nil
}
