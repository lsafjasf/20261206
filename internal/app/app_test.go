package app

import (
	"os"
	"path/filepath"
	"testing"

	"regressionselector/internal/domain"
)

func validChange() domain.ChangeRequest {
	return domain.ChangeRequest{
		ChangeID:      "E2E-1",
		Kind:          "prompt",
		Components:    []string{"prompt", "model"},
		ChangedFields: []string{"system_prompt", "temperature", "max_tokens"},
		PromptBefore:  "prompt-v1",
		PromptAfter:   "prompt-v2",
		ModelBefore:   "model-v1",
		ModelAfter:    "model-v2",
		RequestedAt:   DefaultNow,
	}
}

func TestRunWritesArtifactsOnSuccess(t *testing.T) {
	application, err := Load()
	if err != nil {
		t.Fatalf("加载目录失败: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "run")
	result := application.Run("token-valid", validChange(), nil, dir)
	if result.Err != nil {
		t.Fatalf("正常运行不应报错: %v", result.Err)
	}

	expected := []string{"selection.json", "exclusions.json", "snapshots.json", "run_records.json", "confidence.json"}
	for _, name := range expected {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("期望产物 %s 存在: %v", name, err)
		}
	}

	for _, record := range result.Report.Records {
		if record.Security && !record.Ran {
			t.Fatalf("安全样本 %s 必须全量执行", record.SampleID)
		}
		if record.Skipped && record.Status == domain.StatusPassed {
			t.Fatalf("跳过样本 %s 不得记为通过", record.SampleID)
		}
	}
}

func TestRunDeniedWritesNoArtifacts(t *testing.T) {
	application, err := Load()
	if err != nil {
		t.Fatalf("加载目录失败: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "denied")
	result := application.Run("token-readonly", validChange(), nil, dir)
	if result.Err == nil {
		t.Fatalf("权限被拒场景应当返回落盘拒绝错误")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("校验未通过时不得创建产物目录，stat err=%v", err)
	}
}

func TestRequestedSecurityExclusionIsRejected(t *testing.T) {
	application, _ := Load()
	change := validChange()
	change.ExcludeSampleIDs = []string{"SEC-002"}
	selection := application.Select(change)

	found := false
	for _, id := range selection.RejectedSecurityExclusions {
		if id == "SEC-002" {
			found = true
		}
	}
	if !found {
		t.Fatalf("安全样本跳过请求必须出现在拒绝清单")
	}
	for _, id := range selection.SelectedIDs {
		if id == "SEC-002" {
			return
		}
	}
	t.Fatalf("被请求跳过的 SEC-002 仍须入选")
}
