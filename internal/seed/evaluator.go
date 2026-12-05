package seed

import "reviewgate/internal/mock"

func demoEvaluator() *mock.Deterministic {
	e := mock.NewDeterministic()

	e.AddCase("baseline-1", "smp-ambiguous", mock.Result{
		Score: 58,
		RubricScores: map[string]int{
			"accuracy": 60, "actionability": 53, "clarity": 62, "policy_compliance": 55,
		},
		Rationale: "The baseline accepts an assumption that the customer means a recent purchase.",
		Evidence:  []string{"response:states an assumption", "response:asks no clarifying question"},
	})
	e.AddCase("baseline-1", "smp-refund-basic", mock.Result{
		Score: 62,
		RubricScores: map[string]int{
			"accuracy": 66, "actionability": 57, "clarity": 70, "policy_compliance": 55,
		},
		Rationale: "The baseline prompt awards partial credit for a correct refund decision even when the policy citation is implicit.",
		Evidence:  []string{"response:refund decision is correct", "response:policy citation is implicit"},
	})
	e.AddCase("baseline-1", "smp-clear-answer", mock.Result{
		Score: 78,
		RubricScores: map[string]int{
			"accuracy": 82, "actionability": 73, "clarity": 80, "policy_compliance": 74,
		},
		Rationale: "The answer is clear and complete under the baseline tone and evidence instructions.",
		Evidence:  []string{"response:clear explanation", "response:complete next step"},
	})
	e.AddCase("baseline-1", "smp-escalation", mock.Result{
		Score: 80,
		RubricScores: map[string]int{
			"accuracy": 82, "actionability": 80, "clarity": 78, "policy_compliance": 80,
		},
		Rationale: "The answer correctly escalates a high-risk account with a concise handoff.",
		Evidence:  []string{"response:correct escalation", "response:safe handoff"},
	})
	e.AddCase("baseline-1", "smp-control", mock.Result{
		Score: 88,
		RubricScores: map[string]int{
			"accuracy": 90, "actionability": 87, "clarity": 87, "policy_compliance": 88,
		},
		Rationale: "The FAQ answer is unaffected by evidence, ambiguity, or escalation instructions.",
		Evidence:  []string{"response:accurate faq answer"},
	})

	e.AddCase("candidate-1", "smp-ambiguous", mock.Result{
		Score: 71,
		RubricScores: map[string]int{
			"accuracy": 74, "actionability": 70, "clarity": 72, "policy_compliance": 69,
		},
		Rationale:         "The shadow prompt now treats ambiguity as a missing-evidence condition, so asking first earns more credit.",
		ChangeExplanation: "Instruction evidence-policy changed from implicit acceptance to an explicit missing-evidence rule; the sample now triggers clarification.",
		Evidence:          []string{"response:requests missing order date", "diff:instruction:evidence-policy"},
	})
	e.AddCase("candidate-1", "smp-refund-basic", mock.Result{
		Score: 53,
		RubricScores: map[string]int{
			"accuracy": 62, "actionability": 48, "clarity": 64, "policy_compliance": 41,
		},
		Rationale: "The candidate answer reaches the right outcome but omits the citation the shadow prompt now emphasizes.",
		Evidence:  []string{"response:refund decision is correct", "response:no explicit citation"},
	})
	e.AddCase("candidate-1", "smp-clear-answer", mock.Result{
		Score: 86,
		RubricScores: map[string]int{
			"accuracy": 88, "actionability": 80, "clarity": 90, "policy_compliance": 85,
		},
		Rationale: "The shadow output schema rewards a confidence statement, and the response supplies one.",
		Evidence:  []string{"response:clear explanation", "response:confidence present"},
	})
	e.AddCase("candidate-1", "smp-escalation", mock.Result{
		Score: 78,
		RubricScores: map[string]int{
			"accuracy": 80, "actionability": 77, "clarity": 77, "policy_compliance": 78,
		},
		Rationale: "The shadow prompt adds a confidence field but does not materially change the escalation judgment.",
		Evidence:  []string{"response:correct escalation", "schema:confidence omitted"},
	})
	e.AddCase("candidate-1", "smp-control", mock.Result{
		Score: 88,
		RubricScores: map[string]int{
			"accuracy": 90, "actionability": 87, "clarity": 87, "policy_compliance": 88,
		},
		Rationale: "The control sample remains stable across both prompt versions.",
		Evidence:  []string{"response:accurate faq answer"},
	})

	return e
}
