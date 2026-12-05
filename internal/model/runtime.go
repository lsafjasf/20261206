package model

import "time"

const (
	StatusActive   = "active"
	StatusShadow   = "shadow"
	StatusArchived = "archived"

	OutcomeUnchanged       = "unchanged"
	OutcomeExplainedFlip   = "explained_flip"
	OutcomeUnexplainedFlip = "unexplained_flip"

	ChangeAdded    = "added"
	ChangeRemoved  = "removed"
	ChangeModified = "modified"
)

// FieldChange is an instruction or example change keyed by stable item ID.
type FieldChange struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Before     any    `json:"before,omitempty"`
	After      any    `json:"after,omitempty"`
	BeforeHash string `json:"before_hash,omitempty"`
	AfterHash  string `json:"after_hash,omitempty"`
}

// ChangeSet groups added, removed, and modified items of one prompt section.
type ChangeSet struct {
	Added    []FieldChange `json:"added"`
	Removed  []FieldChange `json:"removed"`
	Modified []FieldChange `json:"modified"`
}

// SchemaChange is one leaf change inside a JSON output schema.
type SchemaChange struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// Diff compares two prompt versions section by section.
type Diff struct {
	BaseVersionID      string         `json:"base_version_id"`
	CandidateVersionID string         `json:"candidate_version_id"`
	BaseHash           string         `json:"base_hash"`
	CandidateHash      string         `json:"candidate_hash"`
	RubricID           string         `json:"rubric_id"`
	RubricUnchanged    bool           `json:"rubric_unchanged"`
	Instructions       ChangeSet      `json:"instructions"`
	Examples           ChangeSet      `json:"examples"`
	OutputSchema       []SchemaChange `json:"output_schema"`
	Anchors            []string       `json:"anchors"`
	HasDifferences     bool           `json:"has_differences"`
}

// AffectedSample records a sample and the changed anchors it depends on.
type AffectedSample struct {
	SampleID string   `json:"sample_id"`
	Title    string   `json:"title"`
	Reasons  []string `json:"reasons"`
}

// Comparison is the diff plus the sample impact mapping.
type Comparison struct {
	Diff                Diff             `json:"diff"`
	AffectedSamples     []AffectedSample `json:"affected_samples"`
	UnaffectedSampleIDs []string         `json:"unaffected_sample_ids"`
	HasDifferences      bool             `json:"has_differences"`
}

// Evaluation keeps the scoring basis for one side of a shadow comparison.
type Evaluation struct {
	SampleID          string         `json:"sample_id"`
	PromptVersionID   string         `json:"prompt_version_id"`
	PromptHash        string         `json:"prompt_hash"`
	RubricID          string         `json:"rubric_id"`
	Score             int            `json:"score"`
	RubricScores      map[string]int `json:"rubric_scores"`
	Rationale         string         `json:"rationale"`
	ChangeExplanation string         `json:"change_explanation,omitempty"`
	Evidence          []string       `json:"evidence"`
	CreatedAt         time.Time      `json:"created_at"`
}

// Receipt is an immutable, traceable record of one sample comparison.
type Receipt struct {
	ID                  string     `json:"id"`
	RunID               string     `json:"run_id"`
	SampleID            string     `json:"sample_id"`
	Affected            bool       `json:"affected"`
	AffectedReasons     []string   `json:"affected_reasons"`
	Baseline            Evaluation `json:"baseline"`
	Candidate           Evaluation `json:"candidate"`
	Delta               int        `json:"delta"`
	Outcome             string     `json:"outcome"`
	Threshold           int        `json:"threshold"`
	ExplanationAccepted bool       `json:"explanation_accepted"`
	Fingerprint         string     `json:"fingerprint"`
	CreatedAt           time.Time  `json:"created_at"`
}

// Review is a manual-review item created for an unexplained score flip.
type Review struct {
	ID        string    `json:"id"`
	RunID     string    `json:"run_id"`
	ReceiptID string    `json:"receipt_id"`
	SampleID  string    `json:"sample_id"`
	Reason    string    `json:"reason"`
	Delta     int       `json:"delta"`
	Threshold int       `json:"threshold"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// ReviewQueue is the JSON envelope for open review items.
type ReviewQueue struct {
	Reviews []Review `json:"reviews"`
}

// Summary aggregates a shadow run.
type Summary struct {
	SamplesEvaluated int `json:"samples_evaluated"`
	AffectedSamples  int `json:"affected_samples"`
	Unchanged        int `json:"unchanged"`
	ExplainedFlips   int `json:"explained_flips"`
	UnexplainedFlips int `json:"unexplained_flips"`
	ReviewsCreated   int `json:"reviews_created"`
}

// ShadowRun is one complete shadow comparison. It never mutates history.
type ShadowRun struct {
	ID                 string      `json:"id"`
	Mode               string      `json:"mode"`
	Status             string      `json:"status"`
	Actor              string      `json:"actor"`
	BaseVersionID      string      `json:"base_version_id"`
	CandidateVersionID string      `json:"candidate_version_id"`
	Comparison         Comparison  `json:"comparison"`
	Receipts           []Receipt   `json:"receipts"`
	Summary            Summary     `json:"summary"`
	Calibration        Calibration `json:"calibration"`
	CreatedAt          time.Time   `json:"created_at"`
}

// RollbackPoint is a pre-activation snapshot pinned to both version hashes.
type RollbackPoint struct {
	ID                 string    `json:"id"`
	RunID              string    `json:"run_id"`
	BaseVersionID      string    `json:"base_version_id"`
	BaseHash           string    `json:"base_hash"`
	CandidateVersionID string    `json:"candidate_version_id"`
	CandidateHash      string    `json:"candidate_hash"`
	Reason             string    `json:"reason"`
	CreatedBy          string    `json:"created_by"`
	CreatedAt          time.Time `json:"created_at"`
}

// Event is one append-only audit event.
type Event struct {
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

// Access records how the archive file mode was chosen for the current caller.
type Access struct {
	Actor                 string `json:"actor"`
	FileMode              string `json:"file_mode"`
	PreservedExistingMode bool   `json:"preserved_existing_mode"`
}

// Archive is the permission-sensitive JSON snapshot of the review gate.
type Archive struct {
	Schema         string          `json:"schema"`
	GeneratedAt    time.Time       `json:"generated_at"`
	Access         Access          `json:"access"`
	Rubric         Rubric          `json:"rubric"`
	Calibration    Calibration     `json:"calibration"`
	ReviewVersions []PromptVersion `json:"review_versions"`
	RollbackPoints []RollbackPoint `json:"rollback_points"`
	ShadowRuns     []ShadowRun     `json:"shadow_runs"`
	Reviews        []Review        `json:"reviews"`
}
