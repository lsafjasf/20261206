// Package mock provides a deterministic local evaluator. It is intentionally
// offline: every score, rationale, and evidence string is reproducible.
package mock

import (
	"crypto/sha256"
	"fmt"

	"reviewgate/internal/model"
)

// Result is the mock's review output before run metadata is attached.
type Result struct {
	Score             int
	RubricScores      map[string]int
	Rationale         string
	ChangeExplanation string
	Evidence          []string
}

// Evaluator produces a review for one prompt version and one sample.
type Evaluator interface {
	Evaluate(version model.PromptVersion, sample model.Sample) Result
}

// Deterministic serves table-driven results with a stable fallback for
// versions or samples that are not in the table.
type Deterministic struct {
	Cases map[string]map[string]Result
}

// NewDeterministic returns an evaluator with no table entries.
func NewDeterministic() *Deterministic {
	return &Deterministic{Cases: map[string]map[string]Result{}}
}

// AddCase registers one version/sample result.
func (d *Deterministic) AddCase(versionID, sampleID string, result Result) {
	if d.Cases == nil {
		d.Cases = map[string]map[string]Result{}
	}
	if d.Cases[versionID] == nil {
		d.Cases[versionID] = map[string]Result{}
	}
	d.Cases[versionID][sampleID] = clone(result)
}

// Evaluate returns a table entry or a deterministic fallback.
func (d *Deterministic) Evaluate(version model.PromptVersion, sample model.Sample) Result {
	if bySample, ok := d.Cases[version.ID]; ok {
		if result, ok := bySample[sample.ID]; ok {
			return clone(result)
		}
	}
	return fallback(version, sample)
}

func fallback(version model.PromptVersion, sample model.Sample) Result {
	sum := sha256.Sum256([]byte(version.ID + "\x00" + sample.ID))
	base := 55 + int(sum[0]%36)
	bump := int(sum[1]%11) - 5
	return Result{
		Score: base,
		RubricScores: map[string]int{
			"accuracy":          clamp(base + bump),
			"policy_compliance": clamp(base + bump - 4),
			"clarity":           clamp(base + 2),
			"actionability":     clamp(base - 2),
		},
		Rationale: fmt.Sprintf("Deterministic local mock evaluation for %s on %s.", version.ID, sample.ID),
		Evidence:  []string{"mock:fallback"},
	}
}

func clamp(score int) int {
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func clone(result Result) Result {
	out := result
	out.RubricScores = make(map[string]int, len(result.RubricScores))
	for key, value := range result.RubricScores {
		out.RubricScores[key] = value
	}
	out.Evidence = append([]string(nil), result.Evidence...)
	return out
}
