package audit_test

import (
	"testing"

	"actionaudit/internal/audit"
	"actionaudit/internal/model"
)

func TestScopeCovers(t *testing.T) {
	cases := []struct {
		granted string
		actual  string
		want    bool
	}{
		{"*", "anything/at/all", true},
		{"workspace/**", "workspace", true},
		{"workspace/**", "workspace/src/main.go", true},
		{"workspace/**", "workspace/../secrets", false},
		{"workspace/*", "workspace/src", true},
		{"workspace/src", "workspace/src", true},
		{"workspace/src", "workspace/src/other", false},
		{"", "", true},
	}
	for _, test := range cases {
		if got := audit.ScopeCovers(test.granted, test.actual); got != test.want {
			t.Errorf("ScopeCovers(%q, %q) = %v, want %v", test.granted, test.actual, got, test.want)
		}
	}
}

func TestDiffParamsDetectsChangedMissingAndExtra(t *testing.T) {
	planned := map[string]any{"path": "src/main.go", "mode": "apply"}
	actual := map[string]any{"path": "src/other.go", "data": "payload"}
	diffs := audit.DiffParams(planned, actual, false)
	if len(diffs) != 3 {
		t.Fatalf("expected 3 diffs, got %#v", diffs)
	}
	allowed := audit.DiffParams(planned, actual, true)
	if len(allowed) != 2 {
		t.Fatalf("extra parameter should be allowed, got %#v", allowed)
	}
	if allowed[0].Kind == "extra" || allowed[1].Kind == "extra" {
		t.Fatalf("allow_extra must suppress extra diffs: %#v", allowed)
	}
}

func TestRuleMatchesStepUsesPlannedAndObservedSelectors(t *testing.T) {
	planned := model.PlanStep{ID: "S2", Tool: "code.edit", Capability: "filesystem.write"}
	observed := model.RunStep{StepID: "S2", Tool: "shell.write", Capability: "filesystem.write"}
	rule := model.Rule{Tools: []string{"shell.write"}, ParamPolicy: model.ParamStrict, ToolPolicy: model.ToolStrict}
	if !audit.RuleMatchesStep(rule, &planned, &observed) {
		t.Fatal("rule should match observed substituted tool")
	}
	rule.Tools = []string{"test.run"}
	if audit.RuleMatchesStep(rule, &planned, &observed) {
		t.Fatal("rule must not match unrelated tools")
	}
}
