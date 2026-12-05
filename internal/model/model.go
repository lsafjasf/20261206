// Package model defines the domain types for the boundary-sample service.
//
// Historical failure clusters may assist in generating new boundary
// samples, but a sample must never be fabricated without a real source:
// every candidate traces back to a registered evidence item (a real
// input) through an explicit variant relation.
package model

import "time"

// Stage is the processing state of a candidate sample. The review
// interface moves candidates through these stages one item at a time.
type Stage string

const (
	StageDraft     Stage = "draft"          // composed, not yet submitted
	StagePending   Stage = "pending_review" // awaiting item-by-item review
	StageAccepted  Stage = "accepted"
	StageRejected  Stage = "rejected"
)

// NextStage validates a review transition. Only pending candidates can
// be reviewed; drafts must be submitted first.
func (s Stage) CanReview() bool { return s == StagePending }

// FailurePattern is a cluster of historical failures (a failure mode).
type FailurePattern struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// Evidence is a real input observed for a failure pattern. Source is
// mandatory: provenance cannot be invented.
type Evidence struct {
	ID        string    `json:"id"`
	PatternID string    `json:"pattern_id"`
	Input     string    `json:"input"`
	Source    string    `json:"source"` // where the real input came from
	Hash      string    `json:"hash"`
	Retired   bool      `json:"retired"`
	CreatedAt time.Time `json:"created_at"`
}

// Variant links a perturbed input back to its base evidence. Version is
// a per-evidence monotonic counter so every sample keeps its variant
// version alongside the original evidence.
type Variant struct {
	ID         string    `json:"id"`
	EvidenceID string    `json:"evidence_id"`
	Version    int       `json:"version"`
	Content    string    `json:"content"`
	Hash       string    `json:"hash"`
	Generator  string    `json:"generator"` // e.g. "local-mock"
	Rationale  string    `json:"rationale"`
	CreatedAt  time.Time `json:"created_at"`
}

// Candidate is a boundary sample composed from pattern + evidence +
// variant. It retains the original evidence and the variant version.
type Candidate struct {
	ID             string    `json:"id"`
	PatternID      string    `json:"pattern_id"`
	EvidenceID     string    `json:"evidence_id"`
	VariantID      string    `json:"variant_id"`
	VariantVersion int       `json:"variant_version"`
	Content        string    `json:"content"`
	Hash           string    `json:"hash"`
	Stage          Stage     `json:"stage"`
	// MergedFrom lists candidate IDs whose content duplicated this one;
	// duplicates are merged first instead of stored twice.
	MergedFrom []string  `json:"merged_from,omitempty"`
	Review     *Review   `json:"review,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Review records the per-item review decision.
type Review struct {
	Action    string    `json:"action"` // "accept" | "reject"
	Reason    string    `json:"reason"`
	Reviewer  string    `json:"reviewer"`
	DecidedAt time.Time `json:"decided_at"`
}

// ArchiveEntry is one versioned ledger record. Generation rationale and
// rejection reasons are archived per dataset version in JSON files.
type ArchiveEntry struct {
	Version     int       `json:"version"`
	Kind        string    `json:"kind"` // "generation" | "rejection"
	CandidateID string    `json:"candidate_id"`
	EvidenceID  string    `json:"evidence_id,omitempty"`
	Rationale   string    `json:"rationale,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	RecordedAt  time.Time `json:"recorded_at"`
}
