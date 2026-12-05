package mock

import (
	"testing"

	"regressionselector/internal/catalog"
	"regressionselector/internal/domain"
)

func tokens() []catalog.Token {
	return []catalog.Token{
		{Token: "ok", Role: "tester", Scopes: []string{"read", "run"}, Active: true},
		{Token: "ro", Role: "viewer", Scopes: []string{"read"}, Active: true},
		{Token: "off", Role: "tester", Scopes: []string{"run"}, Active: false},
	}
}

func sample() domain.Sample {
	return domain.Sample{
		ID:                "S1",
		Component:         "model",
		StablePaths:       []string{"data.decision"},
		AllowedDriftPaths: []string{"meta.model_id", "meta.prompt_hash"},
		ExpectStatus:      200,
	}
}

func change() domain.ChangeRequest {
	return domain.ChangeRequest{
		PromptBefore: "v1", PromptAfter: "v2",
		ModelBefore: "m1", ModelAfter: "m2",
	}
}

func TestAuthorizeCases(t *testing.T) {
	server := New(tokens(), nil)
	cases := []struct {
		token   string
		wantErr bool
		code    string
	}{
		{"ok", false, ""},
		{"", true, "missing_token"},
		{"unknown", true, "unknown_token"},
		{"ro", true, "scope_denied"},
		{"off", true, "token_revoked"},
	}
	for _, testCase := range cases {
		_, err := server.Authorize(testCase.token)
		if testCase.wantErr && err == nil {
			t.Fatalf("token=%q 期望权限错误", testCase.token)
		}
		if !testCase.wantErr && err != nil {
			t.Fatalf("token=%q 意外错误 %v", testCase.token, err)
		}
		if testCase.wantErr && err.Code != testCase.code {
			t.Fatalf("token=%q 错误码 got=%s want=%s", testCase.token, err.Code, testCase.code)
		}
	}
}

func TestCallRequiresPermissionBeforeReturningBody(t *testing.T) {
	server := New(tokens(), nil)
	if _, err := server.Call("ro", sample(), After, change()); err == nil {
		t.Fatalf("缺少 run 权限的调用必须被拒绝")
	}
	resp, err := server.Call("ok", sample(), After, change())
	if err != nil {
		t.Fatalf("合法调用不应报错: %v", err)
	}
	if resp.Status != 200 {
		t.Fatalf("状态码 got=%d", resp.Status)
	}
}

func TestDiffPathsDetectsMetaAndStableDrift(t *testing.T) {
	server := New(tokens(), nil)
	before, _ := server.Call("ok", sample(), Before, change())
	after, _ := server.Call("ok", sample(), After, change())
	diffs := DiffPaths(before.Body, after.Body)

	want := map[string]bool{"meta.model_id": false, "meta.prompt_hash": false}
	for _, diff := range diffs {
		if _, ok := want[diff]; ok {
			want[diff] = true
		}
	}
	for path, found := range want {
		if !found {
			t.Fatalf("期望差异路径 %s，实际=%v", path, diffs)
		}
	}
}

func TestInjectedStableDriftAppears(t *testing.T) {
	server := New(tokens(), []string{"S1"})
	before, _ := server.Call("ok", sample(), Before, change())
	after, _ := server.Call("ok", sample(), After, change())
	diffs := DiffPaths(before.Body, after.Body)
	found := false
	for _, diff := range diffs {
		if diff == "data.drift_marker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("注入的稳定路径漂移必须被检测到，diffs=%v", diffs)
	}
}
