package store_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"actionaudit/internal/audit"
	"actionaudit/internal/model"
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

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	state, err := store.Open(t.TempDir(), repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestOpenSeedsPlansRunsAndRules(t *testing.T) {
	state := openTestStore(t)
	if len(state.Plans()) != 1 || len(state.Runs()) != 5 || len(state.Rules()) != 3 {
		t.Fatalf("unexpected seed counts: plans=%d runs=%d rules=%d", len(state.Plans()), len(state.Runs()), len(state.Rules()))
	}
	for _, name := range []string{"plans.json", "runs.json", "rules.json", "scores.json", "objections.json"} {
		if _, err := os.Stat(filepath.Join(state.Dir(), name)); err != nil {
			t.Fatalf("expected persisted %s: %v", name, err)
		}
	}
	report, err := state.VerifyMockFile()
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK {
		t.Fatalf("mock verify failed: %#v", report)
	}
}

func TestScoresAndObjectionsSurviveReopen(t *testing.T) {
	dir := t.TempDir()
	mockPath := repoMockPath(t)
	state, err := store.Open(dir, mockPath)
	if err != nil {
		t.Fatal(err)
	}
	run, _ := state.Run(1002)
	plan, _ := state.Plan(run.PlanID)
	result := audit.New(state.Rules()).Audit(plan, run)
	firstScore, err := state.SaveAudit(result, "first audit")
	if err != nil {
		t.Fatal(err)
	}
	objection, err := state.AddObjection(1002, "S2", "R-1002-S2-1", "reviewer", "人工异议：越权写入必须保留在审计中")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "audits", "audit-1002.json")); err != nil {
		t.Fatalf("audit JSON not written: %v", err)
	}

	reopened, err := store.Open(dir, mockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Audit(1002); !ok {
		t.Fatal("audit did not survive reopen")
	}
	if got := reopened.Objections(1002, "S2"); len(got) != 1 || got[0].Reason != objection.Reason {
		t.Fatalf("objection did not survive reopen: %#v", got)
	}
	scores := reopened.Scores(1002)
	if len(scores) != 1 || scores[0].ID != firstScore.ID {
		t.Fatalf("first score did not survive reopen: %#v", scores)
	}

	result.Receipts[0].Revision++
	secondScore, err := reopened.SaveAudit(result, "re-audit after objection")
	if err != nil {
		t.Fatal(err)
	}
	scores = reopened.Scores(1002)
	if len(scores) != 2 {
		t.Fatalf("old score must be retained, got %#v", scores)
	}
	if scores[0].Active || scores[0].SupersededAt.IsZero() || scores[0].SupersededBy != secondScore.ID {
		t.Fatalf("old score must be archived, not deleted: %#v", scores[0])
	}
	if !scores[1].Active || scores[1].ID != secondScore.ID {
		t.Fatalf("new score must be active: %#v", scores[1])
	}
}

func TestRuleUpdateKeepsVersionHistory(t *testing.T) {
	dir := t.TempDir()
	state, err := store.Open(dir, repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	old, updated, err := state.UpdateRule("R-CODE-EDIT", model.RulePatch{
		ParamPolicy: policyPtr(model.ParamAllowExtra),
		Operator:    "reviewer",
		Reason:      "允许额外注释参数，不放开能力和范围",
	})
	if err != nil {
		t.Fatal(err)
	}
	if old.Version != 1 || updated.Version != 2 || len(updated.History) != 1 {
		t.Fatalf("unexpected rule version history: old=%#v updated=%#v", old, updated)
	}
	if updated.History[0].ParamPolicy != model.ParamStrict {
		t.Fatalf("history must retain old policy: %#v", updated.History[0])
	}
	reopened, err := store.Open(dir, repoMockPath(t))
	if err != nil {
		t.Fatal(err)
	}
	rule, ok := reopened.Rule("R-CODE-EDIT")
	if !ok || rule.Version != 2 || len(rule.History) != 1 {
		t.Fatalf("rule update did not survive reopen: %#v", rule)
	}
}

func policyPtr(policy model.ParamPolicy) *model.ParamPolicy {
	return &policy
}
