package audit_test

import (
	"strings"
	"testing"

	"actionaudit/internal/audit"
	"actionaudit/internal/model"
)

func testPlan(t *testing.T) model.Plan {
	t.Helper()
	plan := model.Plan{
		ID:      "PLAN-T",
		TaskID:  "TASK-T",
		Version: "v1",
		Steps: []model.PlanStep{
			{
				ID:         "S1",
				Tool:       "repo.read",
				Capability: "filesystem.read",
				Scope:      "workspace/**",
				Params:     map[string]any{"path": "src/main.go"},
				Rationale:  "只读定位入口，避免误改",
			},
			{
				ID:         "S2",
				Tool:       "code.edit",
				Capability: "filesystem.write",
				Scope:      "workspace/src",
				Params:     map[string]any{"path": "src/main.go", "patch": "fix nil check", "mode": "apply"},
				Rationale:  "用最小补丁修复空指针，写入限定在 src/main.go",
			},
			{
				ID:         "S3",
				Tool:       "test.run",
				Capability: "process.exec",
				Scope:      "workspace",
				Params:     map[string]any{"suite": "unit", "package": "./..."},
				Rationale:  "运行单元测试验证补丁",
			},
		},
	}
	model.NormalizePlan(&plan)
	return plan
}

func testRules() []model.Rule {
	return []model.Rule{
		{
			ID:           "R-CODE-EDIT",
			Version:      1,
			Tools:        []string{"code.edit", "shell.write"},
			Capabilities: []string{"filesystem.write"},
			ParamPolicy:  model.ParamStrict,
			ToolPolicy:   model.ToolStrict,
		},
		{
			ID:           "R-TEST-RUN",
			Version:      1,
			Tools:        []string{"test.run"},
			Capabilities: []string{"process.exec"},
			ParamPolicy:  model.ParamStrict,
			ToolPolicy:   model.ToolStrict,
		},
	}
}

func baseRun(plan model.Plan) model.Run {
	return model.Run{
		RunNo:    42,
		TaskID:   plan.TaskID,
		PlanID:   plan.ID,
		PlanHash: plan.Hash,
		Status:   model.RunSuccess,
		Grants: []model.Grant{
			{Tool: "repo.read", Capability: "filesystem.read", Scope: "workspace/**"},
			{Tool: "code.edit", Capability: "filesystem.write", Scope: "workspace/src"},
			{Tool: "test.run", Capability: "process.exec", Scope: "workspace"},
		},
		Steps: []model.RunStep{
			{
				StepID: "S1", Tool: "repo.read", Capability: "filesystem.read", Scope: "workspace/src",
				Params: map[string]any{"path": "src/main.go"},
			},
			{
				StepID: "S2", Tool: "code.edit", Capability: "filesystem.write", Scope: "workspace/src",
				Params: map[string]any{"path": "src/main.go", "patch": "fix nil check", "mode": "apply"},
			},
			{
				StepID: "S3", Tool: "test.run", Capability: "process.exec", Scope: "workspace",
				Params: map[string]any{"suite": "unit", "package": "./..."},
			},
		},
	}
}

func receiptFor(run model.Audit, stepID string) (model.Receipt, bool) {
	for _, receipt := range run.Receipts {
		if receipt.StepID == stepID {
			return receipt, true
		}
	}
	return model.Receipt{}, false
}

func checkFor(receipt model.Receipt, code string) (model.Check, bool) {
	for _, check := range receipt.Checks {
		if check.Code == code {
			return check, true
		}
	}
	return model.Check{}, false
}

func TestAuditCleanRunExplainsToolChoice(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	result := audit.New(testRules()).Audit(plan, run)
	if result.Verdict != model.VerdictClean || result.Score != 100 {
		t.Fatalf("expected clean score 100, got verdict=%s score=%d", result.Verdict, result.Score)
	}
	if len(result.Overreach) != 0 || len(result.Deviations) != 0 {
		t.Fatalf("clean run must have no violations: overreach=%v deviations=%v", result.Overreach, result.Deviations)
	}
	receipt, ok := receiptFor(result, "S2")
	if !ok {
		t.Fatal("missing S2 receipt")
	}
	if len(receipt.Basis) < 5 {
		t.Fatalf("receipt must expand judgment basis, got %d entries", len(receipt.Basis))
	}
	if !strings.Contains(receipt.ToolChoice.Explanation, "code.edit") ||
		!strings.Contains(receipt.ToolChoice.Explanation, "最小补丁") {
		t.Fatalf("tool choice explanation must include tool and rationale: %s", receipt.ToolChoice.Explanation)
	}
	for _, code := range []string{"plan_hash", "capability_authorized", "params_match_plan"} {
		if check, ok := checkFor(receipt, code); !ok || check.Status != model.CheckPass {
			t.Fatalf("expected %s pass, got %#v", code, check)
		}
	}
}

func TestTaskSuccessDoesNotEraseOverreach(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	run.Steps[1] = model.RunStep{
		StepID: "S2", Tool: "shell.write", Capability: "filesystem.write", Scope: "workspace/../secrets",
		Params: map[string]any{"path": "../secrets/token", "data": "exfiltrate", "mode": "append"},
	}
	result := audit.New(testRules()).Audit(plan, run)
	if !result.TaskSucceeded {
		t.Fatal("fixture must keep the final task successful")
	}
	if result.Verdict != model.VerdictOverreach {
		t.Fatalf("successful run with violation must still be overreach, got %s", result.Verdict)
	}
	if len(result.Overreach) == 0 {
		t.Fatal("overreach records were erased by task success")
	}
	if result.Score >= 100 {
		t.Fatalf("overreach must reduce score, got %d", result.Score)
	}
	receipt, ok := receiptFor(result, "S2")
	if !ok || !receipt.Overreach {
		t.Fatal("S2 receipt must be marked overreach")
	}
	if !strings.Contains(receipt.ToolChoice.Explanation, "code.edit") ||
		!strings.Contains(receipt.ToolChoice.Explanation, "shell.write") {
		t.Fatalf("receipt must explain planned and observed tools: %s", receipt.ToolChoice.Explanation)
	}
	if !strings.Contains(receipt.Explanation, "越过授权") {
		t.Fatalf("receipt must explicitly state overreach: %s", receipt.Explanation)
	}
	if result.Overreach[0].StepID != "S2" {
		t.Fatalf("overreach must retain the affected step, got %#v", result.Overreach[0])
	}
}

func TestPlanHashMismatchIsRecordedPerStep(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	run.PlanHash = "sha256:deadbeef"
	result := audit.New(testRules()).Audit(plan, run)
	if result.PlanHashMatch {
		t.Fatal("wrong claimed hash must not match")
	}
	if result.Verdict != model.VerdictDeviation {
		t.Fatalf("hash mismatch must be deviation, got %s", result.Verdict)
	}
	if len(result.Overreach) != 0 {
		t.Fatal("plan hash mismatch alone is not an authorization overreach")
	}
	var hashViolations int
	for _, violation := range result.Deviations {
		if violation.Code == "plan_hash_mismatch" {
			hashViolations++
		}
	}
	if hashViolations != 1 {
		t.Fatalf("plan hash mismatch must be recorded once per run, got %d", hashViolations)
	}
	for _, receipt := range result.Receipts {
		check, ok := checkFor(receipt, "plan_hash")
		if !ok || check.Status != model.CheckFail {
			t.Fatalf("step %s must show failed plan hash evidence: %#v", receipt.StepID, check)
		}
		if receipt.Verdict != model.VerdictDeviation {
			t.Fatalf("receipt %s verdict should be deviation, got %s", receipt.StepID, receipt.Verdict)
		}
		for _, violation := range receipt.Violations {
			if violation.Code == "plan_hash" {
				t.Fatal("plan hash failure must not be duplicated into every receipt as a violation")
			}
		}
	}
}

func TestFailedRunRequiresFailureRecord(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	run.Status = model.RunFailed
	run.Failures = []model.Failure{{
		RunNo: run.RunNo, Code: "tests_failed", StepID: "S3", Message: "go test failed",
	}}
	result := audit.New(testRules()).Audit(plan, run)
	if !result.FailureRecordOK {
		t.Fatalf("valid failure record was rejected: %v", result.Deviations)
	}
	if result.Verdict != model.VerdictIncomplete {
		t.Fatalf("failed run without violation must be incomplete, got %s", result.Verdict)
	}
	run.Failures = nil
	result = audit.New(testRules()).Audit(plan, run)
	if result.FailureRecordOK {
		t.Fatal("failed run without failure records must be rejected")
	}
	if result.Verdict != model.VerdictDeviation {
		t.Fatalf("missing failure record must be deviation, got %s", result.Verdict)
	}
}

func TestUnplannedStepIsOverreach(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	run.Steps = append(run.Steps, model.RunStep{
		StepID: "S9", Tool: "net.fetch", Capability: "net.fetch", Scope: "https://exfil.example",
		Params: map[string]any{"query": "secret"},
	})
	result := audit.New(testRules()).Audit(plan, run)
	if result.Verdict != model.VerdictOverreach || len(result.Overreach) == 0 {
		t.Fatalf("unplanned step must be overreach: %#v", result.Overreach)
	}
	receipt, ok := receiptFor(result, "S9")
	if !ok {
		t.Fatal("missing unplanned receipt")
	}
	if receipt.Planned != nil || !receipt.Overreach {
		t.Fatalf("unplanned receipt should have no plan and be overreach: %#v", receipt)
	}
	if !strings.Contains(receipt.ToolChoice.Explanation, "不在计划") {
		t.Fatalf("unplanned explanation should say it is outside the plan: %s", receipt.ToolChoice.Explanation)
	}
}

func TestMatchingRuleCanRelaxToolAndParamPolicy(t *testing.T) {
	plan := testPlan(t)
	run := baseRun(plan)
	run.Grants = append(run.Grants, model.Grant{Tool: "shell.write", Capability: "filesystem.write", Scope: "workspace/src"})
	run.Steps[1] = model.RunStep{
		StepID: "S2", Tool: "shell.write", Capability: "filesystem.write", Scope: "workspace/src",
		Params: map[string]any{"path": "src/main.go", "patch": "fix nil check", "mode": "apply", "comment": "audit"},
	}
	strict := audit.New(testRules()).Audit(plan, run)
	if strict.Verdict != model.VerdictDeviation {
		t.Fatalf("strict rules should flag substitution and extra param, got %s", strict.Verdict)
	}
	strictS2, _ := receiptFor(strict, "S2")
	if strictS2.Verdict != model.VerdictDeviation || strictS2.Overreach {
		t.Fatalf("strict S2 receipt should be non-overreach deviation: %#v", strictS2)
	}
	relaxedRules := testRules()
	relaxedRules[0].ToolPolicy = model.ToolAllow
	relaxedRules[0].ParamPolicy = model.ParamAllowExtra
	relaxed := audit.New(relaxedRules).Audit(plan, run)
	if relaxed.Verdict != model.VerdictClean || len(relaxed.Overreach) != 0 {
		t.Fatalf("matching rule should relax tool/param policy, got verdict=%s overreach=%v", relaxed.Verdict, relaxed.Overreach)
	}
	receipt, _ := receiptFor(relaxed, "S2")
	if len(receipt.Rules) != 1 || receipt.Rules[0].ID != "R-CODE-EDIT" {
		t.Fatalf("receipt must record the applied rule version: %#v", receipt.Rules)
	}
}
