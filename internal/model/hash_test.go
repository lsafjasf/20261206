package model_test

import (
	"testing"

	"actionaudit/internal/model"
)

func samplePlan(params map[string]any) model.Plan {
	return model.Plan{
		ID:      "PLAN-T",
		TaskID:  "TASK-T",
		Version: "v1",
		Steps: []model.PlanStep{
			{
				ID:         "S1",
				Tool:       "repo.read",
				Capability: "filesystem.read",
				Scope:      "workspace/**",
				Params:     params,
				Rationale:  "只读检查",
			},
		},
	}
}

func TestPlanHashIsDeterministicAcrossMapOrder(t *testing.T) {
	first := samplePlan(map[string]any{"b": 2, "a": 1})
	second := samplePlan(map[string]any{"a": 1, "b": 2})
	if first.ComputeHash() != second.ComputeHash() {
		t.Fatalf("expected equal hashes, got %s and %s", first.ComputeHash(), second.ComputeHash())
	}
	if first.ComputeHash() == "" {
		t.Fatal("plan hash must not be empty")
	}
}

func TestPlanHashChangesWithAuthorizationFields(t *testing.T) {
	base := samplePlan(map[string]any{"path": "src/main.go"})
	changed := base
	changed.Steps = []model.PlanStep{base.Steps[0]}
	changed.Steps[0].Scope = "workspace/src/other"
	if base.ComputeHash() == changed.ComputeHash() {
		t.Fatal("scope change must change the plan hash")
	}
	baseRationale := base
	baseRationale.Steps = []model.PlanStep{base.Steps[0]}
	baseRationale.Steps[0].Rationale = "另一条理由"
	if base.ComputeHash() != baseRationale.ComputeHash() {
		t.Fatal("free-form rationale must not change the authorization hash")
	}
}

func TestNormalizePlanSetsStableHashAndParams(t *testing.T) {
	plan := model.Plan{
		ID:      "PLAN-N",
		TaskID:  "TASK-N",
		Version: "v1",
		Steps: []model.PlanStep{{
			ID:         "S1",
			Tool:       "repo.read",
			Capability: "filesystem.read",
			Scope:      "workspace",
		}},
	}
	model.NormalizePlan(&plan)
	if plan.Steps[0].Params == nil {
		t.Fatal("nil params must normalize to an empty map")
	}
	if plan.Hash == "" {
		t.Fatal("normalized plan must carry a computed hash")
	}
}
