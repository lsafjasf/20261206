package domain

import "time"

// ArchiveRecord is the durable form of one snapshot. A rewrite version and
// every invalidation remain attached to the record instead of being flattened
// into a source-less list.
type ArchiveRecord struct {
	RecordID         string           `json:"record_id"`
	SnapshotID       string           `json:"snapshot_id"`
	SnapshotDigest   string           `json:"snapshot_digest"`
	QueryFingerprint string           `json:"query_fingerprint"`
	Original         OriginalQuery    `json:"original"`
	Rewrites         []RewriteVariant `json:"rewrites"`
	Status           string           `json:"status"`
	ArchivedAt       time.Time        `json:"archived_at"`
	Validation       Validation       `json:"validation"`
}

// Selection is a manual choice of one validated rewrite version.
type Selection struct {
	SelectionID      string    `json:"selection_id"`
	SnapshotID       string    `json:"snapshot_id"`
	ChosenVariantID  string    `json:"chosen_variant_id"`
	ChosenLabel      string    `json:"chosen_label"`
	Operator         string    `json:"operator"`
	Rationale        string    `json:"rationale"`
	SelectedAt       time.Time `json:"selected_at"`
	Validated        bool      `json:"validated"`
	ValidationChecks []string  `json:"validation_checks,omitempty"`
}

// ArchiveDocument is the single rewrite-archive JSON file. It is validated as
// a whole before every atomic write.
type ArchiveDocument struct {
	SchemaVersion  string          `json:"schema_version"`
	UpdatedAt      time.Time       `json:"updated_at"`
	RewriteRecords []ArchiveRecord `json:"rewrite_records"`
	Selections     []Selection     `json:"selections"`
	Invalidations  []Invalidation  `json:"invalidations"`
}

// ArchiveVerification is returned by the read-back verifier. It proves that
// versions, selections and invalidation reasons still cross-check after being
// loaded from disk.
type ArchiveVerification struct {
	Valid         bool     `json:"valid"`
	Records       int      `json:"records"`
	Selections    int      `json:"selections"`
	Invalidations int      `json:"invalidations"`
	Checks        []string `json:"checks"`
	Errors        []string `json:"errors,omitempty"`
}
