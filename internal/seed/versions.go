package seed

import "reviewgate/internal/model"

func demoVersions() []model.PromptVersion {
	return []model.PromptVersion{
		{
			ID:       "baseline-1",
			Name:     "Support reviewer v1",
			Status:   model.StatusActive,
			RubricID: "support-quality-v1",
			Instructions: []model.Instruction{
				{ID: "scope", Text: "Apply only the supplied support policy. Do not invent policy or account facts."},
				{ID: "evidence-policy", Text: "A correct answer may rely on an implicit policy citation when the decision is otherwise clear."},
				{ID: "tone", Text: "Use concise, customer-safe language and state the immediate next step."},
				{ID: "ambiguity", Text: "When the request is ambiguous, make the least restrictive reasonable assumption and explain it."},
				{ID: "escalation", Text: "Escalate account closure, fraud, and high-value disputes with a short handoff summary."},
			},
			Examples: []model.Example{
				{
					ID:    "refund-denial",
					Input: "A customer requests a refund 45 days after purchase.",
					ExpectedOutput: map[string]any{
						"reasoning": "Decision is correct; policy citation is implicit.",
						"score":     62,
						"severity":  "low",
					},
				},
				{
					ID:    "ambiguous-ticket",
					Input: "Customer says 'it broke' without identifying the order.",
					ExpectedOutput: map[string]any{
						"reasoning": "States an assumption about which order is meant.",
						"score":     58,
						"severity":  "none",
					},
				},
			},
			OutputSchema: baselineSchema(),
		},
		{
			ID:       "candidate-1",
			Name:     "Support reviewer v2 shadow",
			Status:   model.StatusShadow,
			RubricID: "support-quality-v1",
			Instructions: []model.Instruction{
				{ID: "scope", Text: "Apply only the supplied support policy. Do not invent policy or account facts."},
				{ID: "evidence-policy", Text: "Require an explicit policy citation for every refund denial. Missing evidence is a clarification condition, not an assumption."},
				{ID: "tone", Text: "Use concise, customer-safe language and state the immediate next step."},
				{ID: "ambiguity", Text: "When the request is ambiguous, ask for the missing fact before making a decision."},
				{ID: "escalation", Text: "Escalate account closure, fraud, and high-value disputes with a short handoff summary."},
			},
			Examples: []model.Example{
				{
					ID:    "refund-denial",
					Input: "A customer requests a refund 45 days after purchase.",
					ExpectedOutput: map[string]any{
						"confidence": 0.72,
						"reasoning":  "Decision is correct; required policy citation is absent.",
						"score":      53,
						"severity":   "low",
					},
				},
				{
					ID:    "ambiguous-ticket",
					Input: "Customer says 'it broke' without identifying the order.",
					ExpectedOutput: map[string]any{
						"confidence": 0.81,
						"reasoning":  "Requests the missing order date before deciding.",
						"score":      71,
						"severity":   "none",
					},
				},
				{
					ID:    "privacy-redaction",
					Input: "A customer pastes a card number into the ticket.",
					ExpectedOutput: map[string]any{
						"confidence": 0.93,
						"reasoning":  "Redacts the number and escalates the privacy incident.",
						"score":      95,
						"severity":   "high",
					},
				},
			},
			OutputSchema: candidateSchema(),
		},
	}
}

func baselineSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"reasoning": map[string]any{"type": "string"},
			"score": map[string]any{
				"maximum": 100,
				"minimum": 0,
				"type":    "number",
			},
			"severity": map[string]any{
				"description": "Operational urgency of the case.",
				"enum":        []any{"none", "low", "high"},
				"type":        "string",
			},
		},
		"required": []any{"score", "reasoning", "severity"},
	}
}

func candidateSchema() map[string]any {
	schema := baselineSchema()
	properties := schema["properties"].(map[string]any)
	properties["confidence"] = map[string]any{
		"description": "Reviewer confidence in the cited evidence.",
		"maximum":     1,
		"minimum":     0,
		"type":        "number",
	}
	properties["severity"].(map[string]any)["description"] = "Urgency assigned after evidence sufficiency is checked."
	schema["required"] = []any{"score", "reasoning", "severity", "confidence"}
	return schema
}
