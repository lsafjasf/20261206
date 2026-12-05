package service

import (
	"context"
	"time"

	"tooltrace/internal/digest"
	"tooltrace/internal/provenance"
	"tooltrace/internal/tool"
)

// Query executes a request, serving from cache when possible and recording
// provenance for every fresh or degraded result.
func (s *Service) Query(ctx context.Context, q Query) (Result, error) {
	callKey, err := CallKey(q)
	if err != nil {
		return Result{}, err
	}

	// A hit replays the stored envelope verbatim, so the original source,
	// version and chain can never be dropped by the cache layer.
	if envelope, ok := s.cache.GetByKey(callKey); ok {
		s.store.RegisterHit(envelope.Provenance.CachePath)
		return toResult(envelope, true), nil
	}

	out, originalVersion, err := s.callChain(ctx, q, q.ForceDegraded)
	if err != nil {
		return Result{}, err
	}

	origin := originHop(out.Hops)
	degraded := origin.Stage == tool.KindFallback || q.ForceDegraded
	if degraded && origin.Stage != tool.KindFallback {
		out.Hops[0].Stage = tool.KindFallback
		origin = out.Hops[0]
	}

	contentDigest, err := digest.Content(out.Content)
	if err != nil {
		return Result{}, err
	}
	id := resultID(contentDigest, origin.SourceID)
	cachePath := s.cache.PathFor(id)

	evidence := provenance.Evidence{
		ToolName:      q.ToolName,
		ToolVersion:   origin.Version,
		ParamSummary:  tool.SummariseParams(q.Params),
		CachePath:     cachePath,
		ContentDigest: contentDigest,
		Chain:         out.Hops,
		CacheHit:      false,
		Degraded:      degraded,
	}
	if degraded {
		evidence.OriginalVersion = originalVersion
	}

	envelope := provenance.Envelope{
		ID:         id,
		Content:    out.Content,
		SourceID:   origin.SourceID,
		Provenance: evidence,
		RecordedAt: nowUTC(),
	}
	if err := s.cache.Put(envelope); err != nil {
		return Result{}, err
	}
	if err := s.cache.PutKey(callKey, id); err != nil {
		return Result{}, err
	}

	s.store.UpsertRelation(provenance.Relation{
		ResultID:      id,
		SourceID:      origin.SourceID,
		ToolVersion:   origin.Version,
		ContentDigest: contentDigest,
		CachePath:     cachePath,
		FirstSeen:     envelope.RecordedAt,
	})
	return toResult(envelope, false), nil
}

func originHop(hops []tool.Hop) tool.Hop {
	if len(hops) == 0 {
		return tool.Hop{}
	}
	return hops[0]
}

func toResult(envelope provenance.Envelope, cacheHit bool) Result {
	evidence := envelope.Provenance
	evidence.CacheHit = cacheHit
	return Result{
		ID:         envelope.ID,
		Content:    envelope.Content,
		SourceID:   envelope.SourceID,
		CacheHit:   cacheHit,
		Degraded:   evidence.Degraded,
		Expandable: true,
		Evidence:   evidence,
	}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }
