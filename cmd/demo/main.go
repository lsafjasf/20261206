// demo 端到端演示预算守卫：绕过风暴拦截、暂停入口、版本绑定的人工放行/
// 追加预算、无副作用收尾，以及台账与本地 mock 的差异范围对账。
//
// 用法：go run ./cmd/demo [data-root]
// 默认数据根目录为 ./data，每次运行写入 data/run-<时间戳>/。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"budgetguard/internal/mocktool"
)

func main() {
	dataRoot := "data"
	if len(os.Args) > 1 {
		dataRoot = os.Args[1]
	}
	runID := time.Now().UTC().Format("20060102T150405.000000000")
	dataDir := filepath.Join(dataRoot, "run-"+runID)

	report, err := mocktool.RunScenario(dataDir, mocktool.DefaultConfig())
	if err != nil {
		fatal(err)
	}
	reportPath := filepath.Join(dataDir, "scenario-report.json")
	reportData, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(reportPath, reportData, 0o644); err != nil {
		fatal(err)
	}

	fmt.Println("== 事件时间线 ==")
	for _, ev := range report.Events {
		mark := "OK  "
		if !ev.OK {
			mark = "BLOCK"
		}
		fmt.Printf("[%s] %-26s %s\n", mark, ev.Step, ev.At.Format("15:04:05.000"))
		if ev.Detail != "" {
			fmt.Printf("        %s\n", ev.Detail)
		}
	}

	rec := report.Reconciliation
	fmt.Println("\n== 台账 ↔ 本地 mock 对账 ==")
	fmt.Printf("工具回传记录 %d 条，mock 真实执行 %d 次\n", rec.ToolCallbackCount, rec.MockExecutionCount)
	fmt.Printf("Token：台账 %d / mock %d（匹配=%v）\n", rec.LedgerTokens, rec.MockTokens, rec.TokensMatch)
	fmt.Printf("工具次数：台账 %d / mock %d（匹配=%v）\n", rec.LedgerToolCalls, rec.MockToolCalls, rec.CallsMatch)
	fmt.Printf("耗时：守卫计时 %dms / mock 自测 %dms，总差 %dms，逐调用差 [%d, %d]ms（容差内=%v）\n",
		rec.LedgerDurationMS, rec.MockDurationMS, rec.DurationTotalDiffMS,
		rec.DurationPerCallDiffMin, rec.DurationPerCallDiffMax, rec.DurationWithinTolerance)
	fmt.Printf("高成本越权/绕过拒绝 %d 次，拦截时涉及预估 Token %d\n",
		rec.DeniedMutatingAttempts, rec.PreventedEstimatedTokens)
	fmt.Println("\n== 预估 vs 实际差异范围 ==")
	v := rec.Variance
	fmt.Printf("Token 差异区间 [%d, %d]（预估合计 %d / 实际合计 %d）\n",
		v.TokenDiffMin, v.TokenDiffMax, v.TokenEstimatedTotal, v.TokenActualTotal)
	fmt.Printf("耗时差异区间 [%d, %d]ms（预估合计 %dms / 实际合计 %dms）\n",
		v.DurationDiffMin, v.DurationDiffMax, v.DurationEstimatedTotal, v.DurationActualTotal)
	fmt.Printf("工具次数差异区间 [%d, %d]\n", v.CallCountDiffMin, v.CallCountDiffMax)
	fmt.Println("\n== 超额来源分布 ==")
	for kind, n := range rec.OverrunKindCounts {
		fmt.Printf("- %-24s %d 笔，超额合计 %d\n", kind, n, rec.OverrunExcessByKind[kind])
	}

	fmt.Println("\n== 断言核对 ==")
	allPass := true
	for name, pass := range report.Assertions {
		if !pass {
			allPass = false
		}
		fmt.Printf("[%v] %s\n", pass, name)
	}

	fmt.Println("\n== 落盘 JSON 文件 ==")
	fmt.Printf("任务状态: %s\n", filepath.Join(dataDir, "tasks", report.TaskID+".json"))
	fmt.Printf("预算快照: %s（%d 条）\n", filepath.Join(dataDir, "snapshots.json"), len(report.Snapshots))
	fmt.Printf("超额来源: %s（%d 条）\n", filepath.Join(dataDir, "overruns.json"), len(report.OverrunSources))
	fmt.Printf("人工放行: %s（%d 条）\n", filepath.Join(dataDir, "approvals.json"), len(report.Approvals))
	fmt.Printf("场景报告: %s\n", reportPath)

	if !allPass {
		fmt.Fprintln(os.Stderr, "\n存在未通过断言，详见场景报告。")
		os.Exit(1)
	}
	fmt.Println("\n全部断言通过。")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "demo failed:", err)
	os.Exit(1)
}
