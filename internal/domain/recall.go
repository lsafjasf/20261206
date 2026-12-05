package domain

import "time"

// RecallItem is one result. SourceID is repeated on the item so a result can
// never lose the provenance of the variant that recalled it.
type RecallItem struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Price    int      `json:"price"`
	Tags     []string `json:"tags,omitempty"`
	SourceID string   `json:"source_id"`
}

// SourceRecall is the result set for exactly one source: the original question
// or one validated rewrite variant.
type SourceRecall struct {
	SourceID        string       `json:"source_id"`
	SourceKind      string       `json:"source_kind"`
	SnapshotID      string       `json:"snapshot_id"`
	SnapshotDigest  string       `json:"snapshot_digest"`
	RewriteVersion  int          `json:"rewrite_version,omitempty"`
	Strategy        string       `json:"strategy,omitempty"`
	Label           string       `json:"label"`
	SourceText      string       `json:"source_text"`
	ScopeBroadened  bool         `json:"scope_broadened"`
	NegationChanged bool         `json:"negation_changed"`
	Constraints     []Constraint `json:"constraints"`
	ResultCount     int          `json:"result_count"`
	Results         []RecallItem `json:"results"`
}

// RecallGroup is the controlled query response. It intentionally has no
// top-level merged result array: each source is kept side by side.
type RecallGroup struct {
	SnapshotID     string         `json:"snapshot_id"`
	SnapshotDigest string         `json:"snapshot_digest"`
	OriginalText   string         `json:"original_text"`
	Status         string         `json:"status"`
	MergeMode      string         `json:"merge_mode"`
	ExecutedAt     time.Time      `json:"executed_at"`
	SourceCount    int            `json:"source_count"`
	Sources        []SourceRecall `json:"results_by_source"`
}
