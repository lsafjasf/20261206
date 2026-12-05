// Package model contains the domain types for the review-gate service.
package model

import "time"

// Criterion is one weighted dimension in a scoring rubric.
type Criterion struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	Weight      float64 `json:"weight"`
}

// Rubric is the scoring standard. Prompt versions may reference it but a
// shadow run never rewrites it.
type Rubric struct {
	ID        string      `json:"id"`
	Version   string      `json:"version"`
	Criteria  []Criterion `json:"criteria"`
	CreatedAt time.Time   `json:"created_at"`
}

// Instruction is one named instruction block in a prompt version.
type Instruction struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Example is a prompt few-shot example.
type Example struct {
	ID             string         `json:"id"`
	Input          string         `json:"input"`
	ExpectedOutput map[string]any `json:"expected_output"`
}

// PromptVersion is a versioned evaluation prompt. Status is active, shadow,
// or archived. A shadow version is never allowed to replace the active one.
type PromptVersion struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Status       string         `json:"status"`
	RubricID     string         `json:"rubric_id"`
	Instructions []Instruction  `json:"instructions"`
	Examples     []Example      `json:"examples"`
	OutputSchema map[string]any `json:"output_schema"`
}

// Sample is a review fixture. References lists diff anchors that the sample
// depends on (for example "instruction:evidence-policy").
type Sample struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Content    string   `json:"content"`
	References []string `json:"references,omitempty"`
}

// Calibration holds the thresholds that decide whether a score change is
// material and whether an explanation is long enough to be reviewed.
type Calibration struct {
	ScoreDeltaThreshold int       `json:"score_delta_threshold"`
	ExplanationMinChars int       `json:"explanation_min_chars"`
	UpdatedAt           time.Time `json:"updated_at"`
}
