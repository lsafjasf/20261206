package mocktool

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"budgetguard/internal/budget"
)

// TestRunScenario 运行完整端到端场景并要求全部断言通过，
// 同时核对 JSON 制品文件与台账/mock 对账不变量。
func TestRunScenario(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	rep, err := RunScenario(dir, FastConfig())
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	for name, pass := range rep.Assertions {
		if !pass {
			t.Errorf("场景断言失败: %s", name)
		}
	}
	if !rep.AllPass {
		t.Fatal("场景报告 AllPass=false")
	}

	rec := rep.Reconciliation
	if !rec.TokensMatch {
		t.Errorf("Token 台账(%d) 与 mock(%d) 不一致", rec.LedgerTokens, rec.MockTokens)
	}
	if !rec.CallsMatch {
		t.Errorf("工具次数台账(%d) 与 mock(%d) 不一致", rec.LedgerToolCalls, rec.MockToolCalls)
	}
	if !rec.DurationWithinTolerance {
		t.Errorf("耗时对账超出容差: totalDiff=%d perCall=[%d,%d]",
			rec.DurationTotalDiffMS, rec.DurationPerCallDiffMin, rec.DurationPerCallDiffMax)
	}
	if rec.OverrunKindCounts[budget.OverrunWaiverOvershoot] != 1 {
		t.Errorf("应有 1 笔 waiver_overshoot，分布=%v", rec.OverrunKindCounts)
	}
	if rec.DeniedMutatingAttempts != 6 {
		t.Errorf("高成本拒绝次数应为 6，实际 %d", rec.DeniedMutatingAttempts)
	}

	for _, name := range []string{"snapshots.json", "overruns.json", "approvals.json"} {
		path := filepath.Join(dir, name)
		if info, statErr := os.Stat(path); statErr != nil || info.IsDir() {
			t.Errorf("制品文件缺失或不可读: %s (%v)", path, statErr)
		}
	}
	taskFile := filepath.Join(dir, "tasks", rep.TaskID+".json")
	if _, statErr := os.Stat(taskFile); statErr != nil {
		t.Errorf("任务状态文件缺失: %s (%v)", taskFile, statErr)
	}
	if rep.FinalReport == nil || rep.FinalReport.Totals.Tokens <= 0 {
		t.Fatalf("收尾报告缺失或用量为零: %+v", rep.FinalReport)
	}
}

// TestProviderGroundTruth 验证 mock 执行日志与高成本工具的成本区间。
func TestProviderGroundTruth(t *testing.T) {
	p := New(FastConfig())
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		out, err := p.Invoke(ctx, "mock.expensive_generate", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if out.Tokens < 3000 || out.Tokens > 5000 {
			t.Fatalf("高成本工具实际 Token 超出预期区间: %d", out.Tokens)
		}
	}
	execs := p.Executions()
	if len(execs) != 3 {
		t.Fatalf("执行日志应有 3 条, got %d", len(execs))
	}
	if _, ok := p.Spec("mock.slow_echo"); !ok {
		t.Fatal("slow_echo 工具应已注册")
	}
	if len(p.Catalog()) != 4 {
		t.Fatalf("应注册 4 个 mock 工具, got %d", len(p.Catalog()))
	}
}
