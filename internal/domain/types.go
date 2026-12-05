// Package domain contains the stable data model shared by the rewrite
// service, guard, recall engine and JSON archive.
package domain

import "time"

const (
	SourceOriginal = "original"

	StatusValid   = "valid"
	StatusInvalid = "invalid"

	SnapshotReady     = "ready"
	SnapshotCompleted = "completed"
	SnapshotStopped   = "stopped"

	CodeNegationLost           = "negation_lost"
	CodeScopeChangeUnexplained = "scope_change_unexplained"
	CodeConstraintMissing      = "constraint_missing"
)

// Negation is an explicit negative condition found in the original question.
// Token is the marker word, Target is the object that must remain excluded.
type Negation struct {
	Token    string `json:"token"`
	Phrase   string `json:"phrase"`
	Target   string `json:"target"`
	Language string `json:"language"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

// Constraint is a filter constraint attached to the original question or one
// rewrite. Rewrites must carry their own explicit copy; constraints are never
// inherited implicitly from a merged result list.
type Constraint struct {
	Field    string   `json:"field"`
	Operator string   `json:"operator"`
	Values   []string `json:"values"`
	Negation bool     `json:"negation,omitempty"`
	Token    string   `json:"token,omitempty"`
	Source   string   `json:"source"`
	Note     string   `json:"note,omitempty"`
}

// OriginalQuery is the immutable question captured in a QuerySnapshot.
type OriginalQuery struct {
	Text        string       `json:"text"`
	Normalized  string       `json:"normalized"`
	Language    string       `json:"language"`
	Source      string       `json:"source"`
	MockID      string       `json:"mock_id,omitempty"`
	Ambiguity   string       `json:"ambiguity,omitempty"`
	Negations   []Negation   `json:"negations"`
	Constraints []Constraint `json:"constraints"`
}

// QuerySnapshot is the shared immutable anchor for the original question and
// every rewrite. Digest binds the original text and its filter conditions.
type QuerySnapshot struct {
	ID        string        `json:"snapshot_id"`
	Digest    string        `json:"snapshot_digest"`
	Original  OriginalQuery `json:"original"`
	CreatedAt time.Time     `json:"created_at"`
}

// Invalidation explains why a rewrite cannot be used. It is preserved in the
// snapshot and in the JSON archive; invalid rewrites are never silently dropped.
type Invalidation struct {
	Code           string    `json:"code"`
	SnapshotID     string    `json:"snapshot_id"`
	RewriteID      string    `json:"rewrite_id"`
	MissingTokens  []string  `json:"missing_tokens,omitempty"`
	MissingTargets []string  `json:"missing_targets,omitempty"`
	Reason         string    `json:"reason"`
	DetectedAt     time.Time `json:"detected_at"`
}

// RewriteVariant is one versioned rewrite of the original question.
type RewriteVariant struct {
	ID                 string        `json:"id"`
	SnapshotID         string        `json:"snapshot_id"`
	SnapshotDigest     string        `json:"snapshot_digest"`
	Version            int           `json:"version"`
	Strategy           string        `json:"strategy"`
	Label              string        `json:"label"`
	Text               string        `json:"text"`
	ScopeBroadened     bool          `json:"scope_broadened"`
	NegationChanged    bool          `json:"negation_changed"`
	Constraints        []Constraint  `json:"constraints"`
	PreservedNegations []string      `json:"preserved_negations"`
	Status             string        `json:"status"`
	Invalidation       *Invalidation `json:"invalidation,omitempty"`
	GeneratedAt        time.Time     `json:"generated_at"`
}

// Validation records the checks completed before an archive write.
type Validation struct {
	Validated bool     `json:"validated"`
	Checks    []string `json:"checks"`
	Errors    []string `json:"errors,omitempty"`
}

// SnapshotRecord is the complete, queryable view of one snapshot.
type SnapshotRecord struct {
	Snapshot   QuerySnapshot    `json:"snapshot"`
	Rewrites   []RewriteVariant `json:"rewrites"`
	Status     string           `json:"status"`
	Validation Validation       `json:"validation"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
}
