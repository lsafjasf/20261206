// Package experiment implements the fixed-sample quality experiment engine:
// deterministic bucketing, sample-size gating, multi-metric confidence
// intervals with Bonferroni correction, verifiable receipts, rollback rules
// and JSON persistence of groups and stop reasons.
package experiment

import "time"

// MetricType selects how a metric value is interpreted.
type MetricType string

const (
	// MetricLatency is a continuous metric in milliseconds (lower is better).
	MetricLatency MetricType = "latency"
	// MetricErrorRate is a binary 0/1 metric (lower is better).
	MetricErrorRate MetricType = "error_rate"
	// MetricSuccessRate is a binary 0/1 metric (higher is better).
	MetricSuccessRate MetricType = "success_rate"
)

// HigherIsBetter reports the optimization direction of the metric.
func (t MetricType) HigherIsBetter() bool { return t == MetricSuccessRate }

// Binary reports whether the metric only takes 0/1 values.
func (t MetricType) Binary() bool {
	return t == MetricErrorRate || t == MetricSuccessRate
}

// MetricSpec describes one compared metric and its fixed-sample plan.
type MetricSpec struct {
	Name string     `json:"name"`
	Type MetricType `json:"type"`
	// Primary marks the decision metric. At most one metric should be primary;
	// non-primary metrics act as guardrails that must not significantly regress.
	Primary bool    `json:"primary,omitempty"`
	Alpha   float64 `json:"alpha"`
	Beta    float64 `json:"beta"`
	MDE     float64 `json:"mde"`
	SigmaSD float64 `json:"sigmaSd"`
	// RequiredPerGroup is computed deterministically from the fields above.
	RequiredPerGroup int `json:"requiredPerGroup"`
}

// ExperimentSpec is the immutable versioned definition of an experiment.
type ExperimentSpec struct {
	ID               string            `json:"id"`
	Description      string            `json:"description"`
	ModelVersion     string            `json:"modelVersion"`
	ConfigVersion    string            `json:"configVersion"`
	SampleVersion    string            `json:"sampleVersion"`
	Scenarios        []string          `json:"scenarios"`
	Metrics          []MetricSpec      `json:"metrics"`
	AnomalyRateLimit float64           `json:"anomalyRateLimit"`
	CreatedAt        time.Time         `json:"createdAt"`
	Labels           map[string]string `json:"labels,omitempty"`
}

// Group is the treatment/control assignment of one subject.
type Group string

const (
	GroupControl   Group = "control"
	GroupTreatment Group = "treatment"
)

// Status is the lifecycle state of an experiment.
type Status string

const (
	StatusRunning    Status = "running"
	StatusStopped    Status = "stopped"
	StatusRolledBack Status = "rolled_back"
)

// StopReason explains why an experiment left the running state.
type StopReason string

const (
	StopWinDeclared    StopReason = "win_declared"
	StopNoSignificance StopReason = "no_significance_at_fixed_sample"
	StopAnomalyGuard   StopReason = "anomaly_guard_triggered"
	StopManual         StopReason = "manual_stop"
	StopRollback       StopReason = "manual_rollback"
)

// Observation is one processed call record. Caller and processing status are
// retained so failure records stay auditable.
type Observation struct {
	ExperimentID string    `json:"experimentId"`
	Epoch        int       `json:"epoch"`
	SubjectID    string    `json:"subjectId"`
	Group        Group     `json:"group"`
	Scenario     string    `json:"scenario"`
	Caller       string    `json:"caller"`
	Status       string    `json:"status"`
	LatencyMS    float64   `json:"latencyMs"`
	IsError      bool      `json:"isError"`
	IsSuccess    bool      `json:"isSuccess"`
	Anomaly      bool      `json:"anomaly"`
	AnomalyNote  string    `json:"anomalyNote,omitempty"`
	At           time.Time `json:"at"`
}

// FailureRecord is persisted for every failed/invalid processing attempt.
type FailureRecord struct {
	ID           string    `json:"id"`
	ExperimentID string    `json:"experimentId"`
	Epoch        int       `json:"epoch"`
	Caller       string    `json:"caller"`
	SubjectID    string    `json:"subjectId,omitempty"`
	Stage        string    `json:"stage"`
	Reason       string    `json:"reason"`
	At           time.Time `json:"at"`
}
