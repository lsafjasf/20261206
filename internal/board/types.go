// Package board implements model leaderboard comparability logic:
// scores are only comparable when sample overlap, evaluation version
// and refusal policy are consistent.
package board

import "time"

// RefusalPolicy describes how refusals to answer are scored.
type RefusalPolicy string

const (
	RefusalZero     RefusalPolicy = "zero"     // refusal scored as 0
	RefusalExclude  RefusalPolicy = "exclude"  // refusal excluded from average
	RefusalPenalize RefusalPolicy = "penalize" // refusal scored with penalty
)

// Sample is an evaluation item.
type Sample struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Withdrawn bool   `json:"withdrawn,omitempty"`
}

// ScoreRecord is one model's score on one sample under a specific
// evaluation version and refusal policy.
type ScoreRecord struct {
	Model         string        `json:"model"`
	SampleID      string        `json:"sample_id"`
	EvalVersion   string        `json:"eval_version"`
	RefusalPolicy RefusalPolicy `json:"refusal_policy"`
	Score         float64       `json:"score"` // 0..1
	Refused       bool          `json:"refused,omitempty"`
	RecordedAt    time.Time     `json:"recorded_at"`
}

// FailureCode identifies why a comparison or ranking failed.
type FailureCode string

const (
	FailUnknownModel        FailureCode = "unknown_model"
	FailEvalVersionMismatch FailureCode = "eval_version_mismatch"
	FailRefusalMismatch     FailureCode = "refusal_policy_mismatch"
	FailInsufficientOverlap FailureCode = "insufficient_overlap"
	FailNoCommonSamples     FailureCode = "no_common_samples"
)

// Failure describes a single comparability failure with details.
type Failure struct {
	Code    FailureCode `json:"code"`
	Message string      `json:"message"`
}

// Comparison is the result of checking whether two models are comparable.
type Comparison struct {
	ModelA          string    `json:"model_a"`
	ModelB          string    `json:"model_b"`
	Comparable      bool      `json:"comparable"`
	CommonSamples   []string  `json:"common_samples"`
	MissingForA     []string  `json:"missing_for_a"` // sample IDs B has but A lacks
	MissingForB     []string  `json:"missing_for_b"`
	MissingCatsForA []string  `json:"missing_categories_for_a"`
	MissingCatsForB []string  `json:"missing_categories_for_b"`
	Failures        []Failure `json:"failures,omitempty"`
}
