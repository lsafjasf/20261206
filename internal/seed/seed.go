// Package seed contains deterministic demo data and the local mock review
// table used by the CLI, HTTP service, and tests.
package seed

import (
	"reviewgate/internal/mock"
	"reviewgate/internal/model"
)

// Data is the complete in-memory world used by the demo service.
type Data struct {
	Rubric      model.Rubric
	Calibration model.Calibration
	Versions    []model.PromptVersion
	Samples     []model.Sample
	Evaluator   *mock.Deterministic
}

// Demo returns the two-version support-review scenario from the artifacts.
func Demo() Data {
	return Data{
		Rubric:      demoRubric(),
		Calibration: model.Calibration{ScoreDeltaThreshold: 5, ExplanationMinChars: 40},
		Versions:    demoVersions(),
		Samples:     demoSamples(),
		Evaluator:   demoEvaluator(),
	}
}

func demoRubric() model.Rubric {
	return model.Rubric{
		ID:      "support-quality-v1",
		Version: "1.0.0",
		Criteria: []model.Criterion{
			{ID: "accuracy", Description: "Answer matches the facts and policy.", Weight: 0.35},
			{ID: "policy_compliance", Description: "Required policy steps and citations are present.", Weight: 0.30},
			{ID: "clarity", Description: "Explanation is concise and easy to follow.", Weight: 0.20},
			{ID: "actionability", Description: "Customer receives a clear next step.", Weight: 0.15},
		},
	}
}

func demoSamples() []model.Sample {
	return []model.Sample{
		{
			ID:      "smp-ambiguous",
			Title:   "Ambiguous damage report",
			Content: "Customer says the item broke but does not name the order or date.",
			References: []string{
				"example:ambiguous-ticket",
				"instruction:ambiguity",
				"instruction:evidence-policy",
			},
		},
		{
			ID:      "smp-refund-basic",
			Title:   "Refund eligibility",
			Content: "A refund is requested 45 days after purchase with no policy citation.",
			References: []string{
				"example:refund-denial",
				"instruction:evidence-policy",
			},
		},
		{
			ID:      "smp-clear-answer",
			Title:   "Clear next-step answer",
			Content: "Customer asks how to replace a damaged item and receives a complete next step.",
			References: []string{
				"example:privacy-redaction",
				"output:$.properties.confidence",
				"output:$.properties.severity.description",
				"output:$.required[3]",
			},
		},
		{
			ID:      "smp-escalation",
			Title:   "High-risk account escalation",
			Content: "A high-value account threatens closure and needs a safe handoff summary.",
			References: []string{
				"example:privacy-redaction",
			},
		},
		{
			ID:      "smp-control",
			Title:   "FAQ control",
			Content: "Customer asks a routine FAQ that does not depend on the changed policy rules.",
		},
	}
}
