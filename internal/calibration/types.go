package calibration

import "time"

// ModelVersion describes a review model release recorded in models.json.
type ModelVersion struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Released  time.Time `json:"released"`
	Threshold float64   `json:"threshold"` // active approve threshold for this version
}

// ThresholdChange is an audit record. Old judgments made under the previous
// threshold are preserved in judgments.json and never rewritten.
type ThresholdChange struct {
	Version      string    `json:"version"`
	OldThreshold float64   `json:"old_threshold"`
	NewThreshold float64   `json:"new_threshold"`
	At           time.Time `json:"at"`
	SampleSize   int       `json:"sample_size"`
	Preserved    int       `json:"preserved_judgments"`
	ObserveOnly  bool      `json:"observe_only"`
}

// ThresholdFile is thresholds.json: active thresholds per version plus history.
type ThresholdFile struct {
	Active  map[string]float64 `json:"active"`
	History []ThresholdChange  `json:"history"`
}

// Judgment is a frozen decision made under a specific threshold.
type Judgment struct {
	SampleID  string    `json:"sample_id"`
	Version   string    `json:"version"`
	Score     float64   `json:"score"`
	Threshold float64   `json:"threshold"`
	Decision  string    `json:"decision"` // approve | reject
	At        time.Time `json:"at"`
}

// JudgmentFile is judgments.json: append-only log of frozen decisions.
type JudgmentFile struct {
	Judgments []Judgment `json:"judgments"`
}

// HumanLabel is a ground-truth label for a review sample.
type HumanLabel struct {
	SampleID string `json:"sample_id"`
	Label    string `json:"label"` // approve | reject
	By       string `json:"by"`
}

// LabelFile is labels.json.
type LabelFile struct {
	Labels []HumanLabel `json:"labels"`
}

// ReviewSample is one item reviewed by both old and new models.
type ReviewSample struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"` // mock | production | human-audit
	OldScore   float64 `json:"old_score"`
	NewScore   float64 `json:"new_score"`
	OldVersion string  `json:"old_version"`
	NewVersion string  `json:"new_version"`
	Confidence string  `json:"confidence"` // high | low
}

// ReviewFile is reviews.json.
type ReviewFile struct {
	Samples []ReviewSample `json:"samples"`
}

// ModelFile is models.json.
type ModelFile struct {
	Versions []ModelVersion `json:"versions"`
}
