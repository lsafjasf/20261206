package main

import "time"

// Decision outcomes produced by the calibrated gate.
const (
	DecisionPass     = "pass"     // calibrated accuracy clears the threshold
	DecisionReject   = "reject"   // calibrated accuracy is below the threshold
	DecisionReview   = "review"   // interval straddles the threshold: human review
	DecisionRefuse   = "refuse"   // insufficient samples: refuse to answer
	DecisionEscalate = "escalate" // insufficient samples: route to a human
)

// Anomaly kinds flagged on query results that carry sources.
const (
	AnomalyHighScoreError   = "high_score_error"  // high confidence, actually wrong
	AnomalyLowScoreCorrect  = "low_score_correct" // low confidence, actually right
	AnomalyCalibrationDrift = "calibration_drift" // confidence outside calibrated interval
)

// Sample is one feedback record: a model answer with its confidence and
// the observed ground-truth correctness.
type Sample struct {
	Task       string    `json:"task"`
	Version    string    `json:"version"`
	Confidence float64   `json:"confidence"`
	Correct    bool      `json:"correct"`
	Source     string    `json:"source,omitempty"`
	At         time.Time `json:"at"`
}

// Bin is one calibration bucket over a confidence range.
type Bin struct {
	Lower    float64 `json:"lower"`
	Upper    float64 `json:"upper"`
	Count    int     `json:"count"`
	Correct  int     `json:"correct"`
	Accuracy float64 `json:"accuracy"`
	// Wilson 95% interval for the empirical accuracy.
	IntervalLower float64 `json:"interval_lower"`
	IntervalUpper float64 `json:"interval_upper"`
}

// Calibration is the per-(task, version) calibration curve.
type Calibration struct {
	Task    string `json:"task"`
	Version string `json:"version"`
	Bins    []Bin  `json:"bins"`
	Total   int    `json:"total"`
}

// ThresholdSnapshot is an immutable gate configuration. Decisions record
// the snapshot ID in force at decision time, so later threshold updates
// never retroactively rewrite historical decisions.
type ThresholdSnapshot struct {
	ID               string    `json:"id"`
	Task             string    `json:"task"`
	Version          string    `json:"version"`
	PassThreshold    float64   `json:"pass_threshold"`
	MinSamples       int       `json:"min_samples"`
	InsufficientMode string    `json:"insufficient_mode"` // "refuse" or "escalate"
	CreatedAt        time.Time `json:"created_at"`
}

// QueryRequest asks the gate to evaluate one model answer.
type QueryRequest struct {
	Task       string   `json:"task"`
	Version    string   `json:"version"`
	Query      string   `json:"query"`
	Answer     string   `json:"answer,omitempty"`
	Confidence *float64 `json:"confidence,omitempty"` // nil: use local mock
	Sources    []string `json:"sources,omitempty"`
}

// Decision is the recorded outcome of evaluating one query result.
type Decision struct {
	ID                string    `json:"id"`
	Task              string    `json:"task"`
	Version           string    `json:"version"`
	Query             string    `json:"query"`
	Answer            string    `json:"answer"`
	Confidence        float64   `json:"confidence"`
	Sources           []string  `json:"sources,omitempty"`
	Outcome           string    `json:"outcome"`
	ThresholdSnapshot string    `json:"threshold_snapshot"`
	CalibratedLower   float64   `json:"calibrated_lower,omitempty"`
	CalibratedUpper   float64   `json:"calibrated_upper,omitempty"`
	SampleCount       int       `json:"sample_count"`
	Anomalies         []string  `json:"anomalies,omitempty"`
	At                time.Time `json:"at"`
}

// ReviewItem is an entry in the human review queue.
type ReviewItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // anomaly kind or "insufficient_samples"
	Task      string    `json:"task"`
	Version   string    `json:"version"`
	Query     string    `json:"query,omitempty"`
	Detail    string    `json:"detail"`
	Open      bool      `json:"open"`
	CreatedAt time.Time `json:"created_at"`
}
