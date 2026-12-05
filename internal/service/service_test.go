package service_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"actionaudit/internal/model"
	"actionaudit/internal/service"
	"actionaudit/internal/store"
)

func repoMockPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "data", "mock.json")
}

func newService(t *testing.T) (*service.Service, string) {
	t.Helper()
	dir := t.TempDir()
	state, err := store.Open(dir, repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	return service.New(state), dir
}

func TestAuditAllKeepsSuccessfulOverreach(t *testing.T) {
	svc, _ := newService(t)
	summary, err := svc.AuditAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.AuditedRuns) != 5 {
		t.Fatalf("expected 5 audited runs, got %#v", summary.AuditedRuns)
	}
	if !contains(summary.SuccessfulOverreach, 1002) {
		t.Fatalf("successful run 1002 with overreach must stay in summary: %#v", summary)
	}
	if !contains(summary.OverreachRuns, 1003) {
		t.Fatalf("failed run 1003 with overreach missing: %#v", summary)
	}
	auditResult, ok := svc.Store().Audit(1002)
	if !ok {
		t.Fatal("run 1002 audit missing")
	}
	if !auditResult.TaskSucceeded || auditResult.Verdict != model.VerdictOverreach {
		t.Fatalf("success must not clear overreach: %#v", auditResult)
	}
	if len(auditResult.Overreach) == 0 {
		t.Fatal("overreach list is empty after successful run")
	}
}

func TestRuleUpdateRecomputesOnlyAffectedSteps(t *testing.T) {
	svc, dir := newService(t)
	if _, err := svc.AuditAll(); err != nil {
		t.Fatal(err)
	}
	before, ok := svc.Store().Audit(1002)
	if !ok {
		t.Fatal("run 1002 audit missing")
	}
	beforeReceipts := map[string]model.Receipt{}
	for _, receipt := range before.Receipts {
		beforeReceipts[receipt.ID] = receipt
	}
	result, err := svc.UpdateRule("R-CODE-EDIT", model.RulePatch{
		ParamPolicy: paramPolicyPtr(model.ParamIgnore),
		Operator:    "reviewer",
		Reason:      "仅调整代码编辑步骤的参数审计策略",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rule.Version != 2 || result.Report.OldVersion != 1 || result.Report.NewVersion != 2 {
		t.Fatalf("unexpected rule version: %#v", result)
	}
	if len(result.Report.Runs) != 5 {
		t.Fatalf("expected 5 recompute reports, got %d", len(result.Report.Runs))
	}
	for _, runReport := range result.Report.Runs {
		if len(runReport.AffectedStepIDs) != 1 || runReport.AffectedStepIDs[0] != "S2" {
			t.Fatalf("run %d affected %v, want [S2]", runReport.RunNo, runReport.AffectedStepIDs)
		}
		if len(runReport.UnchangedStepIDs) != 2 {
			t.Fatalf("run %d changed unselected steps: %#v", runReport.RunNo, runReport.UnchangedStepIDs)
		}
	}
	after, ok := svc.Store().Audit(1002)
	if !ok {
		t.Fatal("run 1002 audit missing after rule update")
	}
	if !after.TaskSucceeded || len(after.Overreach) == 0 {
		t.Fatalf("rule update must not erase successful overreach: %#v", after.Overreach)
	}
	for _, stepID := range []string{"S1", "S3"} {
		receipt := receiptByStep(t, after, stepID)
		old := receiptByStep(t, before, stepID)
		if receipt.Revision != old.Revision {
			t.Fatalf("unaffected step %s was recomputed: revision %d -> %d", stepID, old.Revision, receipt.Revision)
		}
		if !receipt.ComputedAt.Equal(old.ComputedAt) {
			t.Fatalf("unaffected step %s timestamp changed", stepID)
		}
		if len(receipt.Rules) != len(old.Rules) {
			t.Fatalf("unaffected step %s rules changed: %#v", stepID, receipt.Rules)
		}
	}
	s2 := receiptByStep(t, after, "S2")
	oldS2 := beforeReceipts[s2.ID]
	if s2.Revision != oldS2.Revision+1 {
		t.Fatalf("affected step revision must increment: %d -> %d", oldS2.Revision, s2.Revision)
	}
	if len(s2.Rules) != 1 || s2.Rules[0].Version != 2 {
		t.Fatalf("affected step must use new rule version: %#v", s2.Rules)
	}
	if len(after.RecomputeHistory) != 1 {
		t.Fatalf("expected one recompute history entry, got %#v", after.RecomputeHistory)
	}
	history := after.RecomputeHistory[0]
	if history.RuleID != "R-CODE-EDIT" || history.OldVersion != 1 || history.NewVersion != 2 {
		t.Fatalf("unexpected recompute history: %#v", history)
	}
	if len(history.AffectedStepIDs) != 1 || history.AffectedStepIDs[0] != "S2" {
		t.Fatalf("recompute history affected steps wrong: %#v", history)
	}
	scores := svc.Store().Scores(1002)
	if len(scores) != 2 {
		t.Fatalf("old score must be retained, got %#v", scores)
	}
	if scores[0].Active || !scores[1].Active {
		t.Fatalf("score active flags wrong: %#v", scores)
	}

	reopened, err := store.Open(dir, repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	reopenedAudit, ok := reopened.Audit(1002)
	if !ok {
		t.Fatal("audit missing after reopen")
	}
	if len(reopenedAudit.RecomputeHistory) != 1 {
		t.Fatal("recompute history did not persist")
	}
	if len(reopened.Scores(1002)) != 2 {
		t.Fatal("score history did not persist")
	}
	rule, ok := reopened.Rule("R-CODE-EDIT")
	if !ok || rule.Version != 2 || len(rule.History) != 1 {
		t.Fatalf("rule history did not persist: %#v", rule)
	}
	if _, err := os.Stat(filepath.Join(dir, "audits", "audit-1002.json")); err != nil {
		t.Fatal(err)
	}
}

func receiptByStep(t *testing.T, result model.Audit, stepID string) model.Receipt {
	t.Helper()
	for _, receipt := range result.Receipts {
		if receipt.StepID == stepID {
			return receipt
		}
	}
	t.Fatalf("receipt for step %s missing", stepID)
	return model.Receipt{}
}

func contains(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func paramPolicyPtr(policy model.ParamPolicy) *model.ParamPolicy {
	return &policy
}
