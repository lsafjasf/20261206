// demo 用本地 mock 完整演示：假活跃心跳、重复心跳、停滞接管、
// fencing token 拒绝迟到回写，以及基于 checkpoint 的断点恢复。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"longtask/coordinator"
	"longtask/mock"
)

func main() {
	runID := time.Now().UTC().Format("20060102T150405.000000000")
	dataDir := filepath.Join("data", "run-"+runID)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		fatal(err)
	}

	cfg := coordinator.Config{
		LeaseDuration:   10 * time.Second,
		ProgressTimeout: 25 * time.Second,
		SubtaskTimeout:  20 * time.Second,
	}

	report, state, err := mock.RunScenario(dataDir, cfg)
	if err != nil {
		fatal(err)
	}

	reportData, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fatal(err)
	}
	reportPath := filepath.Join(dataDir, "scenario-report.json")
	if err := os.WriteFile(reportPath, reportData, 0o644); err != nil {
		fatal(err)
	}

	fmt.Println("== 模拟事件时间线 ==")
	for _, ev := range report.Events {
		mark := "OK"
		if !ev.OK {
			mark = "FAIL"
		}
		fmt.Printf("[%s] %-26s %s\n", mark, ev.Step, ev.At.Format("15:04:05"))
		if ev.Err != "" {
			fmt.Printf("        └─ 拒绝原因: %s\n", ev.Err)
		}
	}

	fmt.Println("\n== 接管判定 ==")
	fmt.Printf("触发原因: %v\n", report.TakeoverReasons)
	fmt.Printf("停滞证据条数: %d（已持久化到任务状态的 stallReasons）\n", len(report.TakeoverEvidence))

	fmt.Println("\n== 断点恢复 ==")
	for _, item := range report.ResumeItems {
		fmt.Printf("续跑子任务 %-8s 复用位点 %q（历史尝试 %d 次）\n",
			item.SubtaskID, item.Checkpoint, item.Attempts)
	}

	fmt.Println("\n== 断言核对 ==")
	allPass := true
	for name, pass := range report.Assertions {
		if !pass {
			allPass = false
		}
		fmt.Printf("[%v] %s\n", pass, name)
	}

	fmt.Println("\n== 落盘文件 ==")
	fmt.Printf("任务状态: %s\n", filepath.Join(dataDir, state.TaskID+".json"))
	fmt.Printf("回执流水: %s\n", filepath.Join(dataDir, state.TaskID+"-receipts.jsonl"))
	fmt.Printf("模拟报告: %s\n", reportPath)

	if !allPass {
		os.Exit(1)
	}
	fmt.Println("\n全部断言通过。")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "demo failed:", err)
	os.Exit(1)
}
