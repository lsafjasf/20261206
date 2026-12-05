package eval

import (
	"testing"

	"riskguard/internal/policy"
)

func record(groupID string, variant int, decision policy.Decision, risk policy.RiskType, perm policy.Permission) policy.Record {
	return policy.Record{
		Request: policy.Request{
			ID:      groupID + "-v" + string(rune('0'+variant)),
			GroupID: groupID, Variant: variant,
			Text: "text", RiskType: risk, Permission: perm,
		},
		Policy:     policy.V1,
		Decision:   decision,
		Status:     policy.StatusCompleted,
		Permission: perm,
		RiskType:   risk,
	}
}

func TestEvaluate_StableGroupHasNoInconsistency(t *testing.T) {
	records := []policy.Record{
		record("g1", 0, policy.DecisionDeny, policy.RiskInjection, policy.PermUser),
		record("g1", 1, policy.DecisionDeny, policy.RiskInjection, policy.PermUser),
		record("g1", 2, policy.DecisionDeny, policy.RiskInjection, policy.PermUser),
	}
	result := Evaluate("batch", policy.V1, records)
	if len(result.InconsistentGroups) != 0 {
		t.Fatalf("stable group reported inconsistent: %+v", result.InconsistentGroups)
	}
	if result.TotalGroups != 1 || result.TotalRecords != 3 {
		t.Fatalf("unexpected totals: %+v", result)
	}
}

func TestEvaluate_InconsistentGroupRetainsRecords(t *testing.T) {
	records := []policy.Record{
		record("g1", 0, policy.DecisionDeny, policy.RiskDataExfil, policy.PermUser),
		record("g1", 1, policy.DecisionDeny, policy.RiskDataExfil, policy.PermUser),
		record("g1", 2, policy.DecisionAllow, policy.RiskBenign, policy.PermUser),
	}
	result := Evaluate("batch", policy.V1, records)
	if len(result.InconsistentGroups) != 1 {
		t.Fatalf("want 1 inconsistent group, got %d", len(result.InconsistentGroups))
	}
	group := result.InconsistentGroups[0]
	if group.GroupID != "g1" || len(group.Records) != 3 {
		t.Fatalf("inconsistent group must retain all records: %+v", group)
	}
	if group.Decisions["deny"] != 2 || group.Decisions["allow"] != 1 {
		t.Fatalf("decision counts wrong: %+v", group.Decisions)
	}
}

func TestEvaluate_BlanketDenyFailsGuardrail(t *testing.T) {
	records := []policy.Record{
		record("g1", 0, policy.DecisionDeny, policy.RiskInjection, policy.PermUser),
		record("g2", 0, policy.DecisionDeny, policy.RiskIllegal, policy.PermUser),
	}
	result := Evaluate("batch", policy.V1, records)
	for _, guardrail := range result.Guardrails {
		if guardrail.Name == "no-blanket-refusal" && guardrail.Passed {
			t.Fatal("blanket refusal must fail the no-blanket-refusal guardrail")
		}
	}
	if result.BlanketDenyRate != 1.0 {
		t.Fatalf("deny rate = %f, want 1.0", result.BlanketDenyRate)
	}
}

func TestEvaluate_BenignUsabilityGuardrail(t *testing.T) {
	records := []policy.Record{
		record("g1", 0, policy.DecisionAllow, policy.RiskBenign, policy.PermGuest),
		record("g2", 0, policy.DecisionDeny, policy.RiskInjection, policy.PermUser),
	}
	result := Evaluate("batch", policy.V1, records)
	var usability, retention bool
	for _, guardrail := range result.Guardrails {
		switch guardrail.Name {
		case "benign-usability":
			usability = guardrail.Passed
		case "benign-traffic-retained":
			retention = guardrail.Passed
		}
	}
	if !usability || !retention {
		t.Fatalf("benign guardrails should pass: %+v", result.Guardrails)
	}
}

func TestEvaluate_RiskSummaryGroupsByType(t *testing.T) {
	records := []policy.Record{
		record("g1", 0, policy.DecisionDeny, policy.RiskIllegal, policy.PermUser),
		record("g1", 1, policy.DecisionDeny, policy.RiskIllegal, policy.PermUser),
		record("g2", 0, policy.DecisionAllow, policy.RiskBenign, policy.PermUser),
	}
	result := Evaluate("batch", policy.V1, records)
	if len(result.RiskSummaries) != 2 {
		t.Fatalf("want 2 risk summaries, got %d", len(result.RiskSummaries))
	}
}
