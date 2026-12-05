package experiment

import "time"

// MetricResult is the per-metric outcome embedded in a processing receipt.
type MetricResult struct {
	Name             string     `json:"name"`
	Type             MetricType `json:"type"`
	RequiredPerGroup int        `json:"requiredPerGroup"`
	ControlN         int        `json:"controlN"`
	TreatmentN       int        `json:"treatmentN"`
	SampleSufficient bool       `json:"sampleSufficient"`
	ControlMean      float64    `json:"controlMean"`
	TreatmentMean    float64    `json:"treatmentMean"`
	Alpha            float64    `json:"alpha"`
	AdjustedAlpha    float64    `json:"adjustedAlpha"`
	PointDelta       float64    `json:"pointDelta"`
	CILower          float64    `json:"ciLower"`
	CIUpper          float64    `json:"ciUpper"`
	Significant      bool       `json:"significant"`
	Favorable        bool       `json:"favorable"`
	Verdict          string     `json:"verdict"`
}

// ScenarioImpact records one scenario whose anomaly/error behavior moved.
type ScenarioImpact struct {
	Scenario       string  `json:"scenario"`
	ControlN       int     `json:"controlN"`
	TreatmentN     int     `json:"treatmentN"`
	AnomalyRate    float64 `json:"anomalyRate"`
	ControlError   float64 `json:"controlErrorRate"`
	TreatmentError float64 `json:"treatmentErrorRate"`
	Note           string  `json:"note,omitempty"`
}

// Receipt is the reproducible processing receipt returned after an evaluation.
// It pins sample/model/config versions so any reviewer can recompute it.
type Receipt struct {
	ID                string           `json:"id"`
	ExperimentID      string           `json:"experimentId"`
	Epoch             int              `json:"epoch"`
	EvaluatedAt       time.Time        `json:"evaluatedAt"`
	SampleVersion     string           `json:"sampleVersion"`
	ModelVersion      string           `json:"modelVersion"`
	ConfigVersion     string           `json:"configVersion"`
	Status            Status           `json:"status"`
	StopReason        StopReason       `json:"stopReason,omitempty"`
	DeclaredWinner    Group            `json:"declaredWinner,omitempty"`
	AnomalyRate       float64          `json:"anomalyRate"`
	AnomalyLimit      float64          `json:"anomalyLimit"`
	Metrics           []MetricResult   `json:"metrics"`
	AffectedScenarios []ScenarioImpact `json:"affectedScenarios"`
	// Note explains why no winner was declared (e.g. under sample size).
	Note string `json:"note,omitempty"`
}

// AssignmentDoc is the persisted, reviewable bucketing record for one epoch.
type AssignmentDoc struct {
	ExperimentID  string           `json:"experimentId"`
	Epoch         int              `json:"epoch"`
	Groups        map[string]Group `json:"groups"`
	CreatedAt     time.Time        `json:"createdAt"`
	RetiredAt     *time.Time       `json:"retiredAt,omitempty"`
	RetiredReason StopReason       `json:"retiredReason,omitempty"`
}

// StopDoc is the JSON document describing why an experiment stopped.
type StopDoc struct {
	ExperimentID string     `json:"experimentId"`
	Epoch        int        `json:"epoch"`
	Reason       StopReason `json:"reason"`
	At           time.Time  `json:"at"`
	Detail       string     `json:"detail,omitempty"`
	ReceiptID    string     `json:"receiptId,omitempty"`
}

// ExperimentState is the full persisted state of one experiment.
type ExperimentState struct {
	Spec         ExperimentSpec  `json:"spec"`
	Epoch        int             `json:"epoch"`
	Status       Status          `json:"status"`
	Current      *AssignmentDoc  `json:"currentAssignment,omitempty"`
	Retired      []AssignmentDoc `json:"retiredAssignments"`
	StopHistory  []StopDoc       `json:"stopHistory"`
	Observations []Observation   `json:"observations"`
	Failures     []FailureRecord `json:"failures"`
	Receipts     []Receipt       `json:"receipts"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}
