// Package provenance records where every tool result came from, how it was
// delivered, and whether its cache entry has since been evicted.
package provenance

import "tooltrace/internal/tool"

// Evidence is the expandable detail attached to a query response.
type Evidence struct {
	ToolName        string         `json:"toolName"`
	ToolVersion     string         `json:"toolVersion"`
	ParamSummary    map[string]any `json:"paramSummary"`
	CachePath       string         `json:"cachePath"`
	ContentDigest   string         `json:"contentDigest"`
	Chain           []tool.Hop     `json:"chain"`
	CacheHit        bool           `json:"cacheHit"`
	Degraded        bool           `json:"degraded"`
	OriginalVersion string         `json:"originalVersion,omitempty"`
}

// Envelope is the on-disk cache record. A cache hit reads this envelope
// back, which is what keeps the original source attached to later reads.
type Envelope struct {
	ID         string   `json:"id"`
	Content    any      `json:"content"`
	SourceID   string   `json:"sourceId"`
	Provenance Evidence `json:"provenance"`
	RecordedAt string   `json:"recordedAt"`
}

// Relation links a result to a source and its cache path.
type Relation struct {
	ResultID      string `json:"resultId"`
	SourceID      string `json:"sourceId"`
	ToolVersion   string `json:"toolVersion"`
	ContentDigest string `json:"contentDigest"`
	CachePath     string `json:"cachePath"`
	FirstSeen     string `json:"firstSeen"`
	Hits          int    `json:"hits"`
}

// Eviction marks a cache entry that has been removed from the active cache.
type Eviction struct {
	CachePath string `json:"cachePath"`
	ResultID  string `json:"resultId"`
	Reason    string `json:"reason"`
	EvictedAt string `json:"evictedAt"`
}

// Snapshot is the deduplicated JSON view of lineage state.
type Snapshot struct {
	GeneratedAt string     `json:"generatedAt"`
	Relations   []Relation `json:"relations"`
	Evictions   []Eviction `json:"evictions"`
}
