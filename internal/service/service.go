// Package service orchestrates tool calls, caching, fallbacks and provenance.
package service

import (
	"context"
	"fmt"

	"tooltrace/internal/cache"
	"tooltrace/internal/provenance"
	"tooltrace/internal/tool"
)

// Query is a user request for a tool result.
type Query struct {
	ToolName      string         `json:"toolName"`
	Params        map[string]any `json:"params"`
	ForceDegraded bool           `json:"forceDegraded,omitempty"`
}

// Result is the application view returned to callers. Evidence stays
// available so HTTP/CLI layers can offer an expandable form.
type Result struct {
	ID         string              `json:"id"`
	Content    any                 `json:"content"`
	SourceID   string              `json:"sourceId"`
	CacheHit   bool                `json:"cacheHit"`
	Degraded   bool                `json:"degraded"`
	Expandable bool                `json:"evidenceExpandable"`
	Evidence   provenance.Evidence `json:"evidence"`
}

// Service wires a primary tool, an optional degraded tool, the disk cache
// and the lineage store together.
type Service struct {
	primary  tool.Tool
	fallback tool.Tool
	cache    *cache.Cache
	store    *provenance.Store
}

func New(primary, fallback tool.Tool, diskCache *cache.Cache, store *provenance.Store) *Service {
	return &Service{primary: primary, fallback: fallback, cache: diskCache, store: store}
}

func resultID(contentDigest, sourceID string) string {
	return contentDigest[:19] + "_" + sourceID
}

func (s *Service) callChain(ctx context.Context, q Query, degraded bool) (tool.Output, string, error) {
	active := s.primary
	originalVersion := s.primary.Version()
	if degraded {
		active = s.fallback
	}
	out, err := active.Call(ctx, q.Params)
	if err != nil && !degraded && s.fallback != nil {
		fallbackOut, fallbackErr := s.fallback.Call(ctx, q.Params)
		if fallbackErr != nil {
			return tool.Output{}, originalVersion,
				fmt.Errorf("primary failed: %w; fallback failed: %v", err, fallbackErr)
		}
		fallbackOut.Hops[0].Stage = tool.KindFallback
		fallbackOut.Hops[0].Note = "replaced " + s.primary.SourceID() + " " + originalVersion
		return fallbackOut, originalVersion, nil
	}
	if err != nil {
		return tool.Output{}, originalVersion, err
	}
	return out, originalVersion, nil
}
