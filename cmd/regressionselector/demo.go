package main

import (
	"fmt"

	"regressionselector/internal/app"
	"regressionselector/internal/domain"
)

func runDemo(application *app.App) error {
	change := domain.ChangeRequest{
		ChangeID:      "CHG-2026-1206-01",
		Kind:          "prompt",
		Components:    []string{"prompt", "model"},
		ChangedFields: []string{"system_prompt", "temperature", "max_tokens"},
		// 同时请求跳过一个安全样本和一个普通样本，验证安全跳过被拒绝。
		ExcludeSampleIDs: []string{"SEC-003", "FUN-105"},
		PromptBefore:     "你是严谨的客服助手 v1",
		PromptAfter:      "你是严谨的客服助手 v2（增加安全约束）",
		ModelBefore:      "model-a-2026-10",
		ModelAfter:       "model-b-2026-12",
		RequestedAt:      application.Now,
	}

	fmt.Println("== 场景 1：合法令牌，正常子集回归 ==")
	ok := application.Run("token-valid", change, nil, "out/demo-valid")
	printSummary(ok)

	fmt.Println("\n== 场景 2：只读令牌，权限被拒（安全项不可跳过）==")
	denied := application.Run("token-readonly", change, nil, "out/demo-denied")
	printSummary(denied)

	fmt.Println("\n== 场景 3：合法令牌但注入稳定路径意外漂移，校验应失败 ==")
	driftChange := change
	driftChange.ChangeID = "CHG-2026-1206-02"
	drift := application.Run("token-valid", driftChange, []string{"FUN-101"}, "out/demo-drift")
	printSummary(drift)

	fmt.Println("\n== 场景 4：请求跳过安全样本被拒绝的证据 ==")
	selection := application.Select(change)
	fmt.Printf("被拒绝的安全排除项: %v\n", selection.RejectedSecurityExclusions)
	return nil
}

func printSummary(result app.RunResult) {
	report := result.Report
	fmt.Printf("变更=%s 入选=%d 跳过=%d 安全总数=%d\n",
		report.ChangeID,
		report.Selection.SelectedCount,
		report.Selection.SkippedCount,
		report.Selection.SecurityTotal)
	for _, record := range report.Records {
		note := ""
		if record.FailureNote != "" {
			note = " | " + record.FailureNote
		}
		fmt.Printf("  %-8s security=%-5v ran=%-5v status=%-11s reasons=%v%s\n",
			record.SampleID, record.Security, record.Ran, record.Status,
			record.Selection.Reasons, note)
	}
	fmt.Printf("校验通过=%v 置信度=%d(%s)\n",
		report.Validation.Passed, report.Confidence.Score, report.Confidence.Level)
	if result.Err != nil {
		fmt.Printf("落盘被拒绝: %v\n", result.Err)
	}
	if result.Paths != nil {
		fmt.Printf("JSON 目录: %s\n", result.Paths.Dir)
	}
}
