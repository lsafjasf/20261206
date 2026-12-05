// Package httpapi exposes the provenance-aware service over HTTP.
package httpapi

import (
	"tooltrace/internal/provenance"
	"tooltrace/internal/service"
)

// compactResponse hides the evidence body by default. The flag tells
// clients that evidence exists and how to expand it.
type compactResponse struct {
	ID                 string `json:"id"`
	Content            any    `json:"content"`
	SourceID           string `json:"sourceId"`
	CacheHit           bool   `json:"cacheHit"`
	Degraded           bool   `json:"degraded"`
	EvidenceExpandable bool   `json:"evidenceExpandable"`
	ExpandHint         string `json:"expandHint"`
}

type expandedResponse struct {
	ID       string              `json:"id"`
	Content  any                 `json:"content"`
	SourceID string              `json:"sourceId"`
	CacheHit bool                `json:"cacheHit"`
	Degraded bool                `json:"degraded"`
	Evidence provenance.Evidence `json:"evidence"`
}

func compact(r service.Result) compactResponse {
	return compactResponse{
		ID:                 r.ID,
		Content:            r.Content,
		SourceID:           r.SourceID,
		CacheHit:           r.CacheHit,
		Degraded:           r.Degraded,
		EvidenceExpandable: r.Expandable,
		ExpandHint:         "retry with ?expand=1 to inspect source, version, params and cache path",
	}
}
