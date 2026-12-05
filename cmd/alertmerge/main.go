package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"alertmerge/internal/domain"
	"alertmerge/internal/guard"
	"alertmerge/internal/merger"
	"alertmerge/internal/mock"
	"alertmerge/internal/service"
	"alertmerge/internal/store"
)

func main() {
	dataDir := flag.String("data", filepath.Join("data", "batches"), "directory for batch JSON files")
	flag.Parse()

	base := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	clock := func() time.Time { return base }

	registry := merger.New(clock)
	gd := guard.New(clock)
	st, err := store.New(*dataDir, clock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err)
		os.Exit(1)
	}
	svc := service.New(registry, gd, st, clock)

	fmt.Println("== 1. 从本地 mock 摄入重复告警 ==")
	results := svc.IngestAlerts(mock.Alerts(base))
	caseCount, taskCount := 0, 0
	for _, result := range results {
		if result.CaseCreated {
			caseCount++
		}
		if result.TaskCreated {
			taskCount++
		}
	}
	fmt.Printf("摄入 %d 条告警，合并为 %d 个复核案件，新增 %d 个受影响任务\n", len(results), caseCount, taskCount)

	for _, reviewCase := range registry.List() {
		fmt.Printf("案件 %s key=%s/%s/%s 告警=%d 任务=%d 状态=%s\n",
			reviewCase.ID, reviewCase.Key.RootRequest, reviewCase.Key.Stage,
			reviewCase.Key.Idempotency, reviewCase.AlertCount, len(reviewCase.Tasks), reviewCase.Status())
		for taskID, task := range reviewCase.Tasks {
			fmt.Printf("  - 任务 %s 资源 %s 状态 %s 告警次数 %d\n", taskID, task.Resource, task.Status, task.AlertCount)
		}
	}

	fmt.Println("\n== 2. 通知按批次持久化 ==")
	for _, reviewCase := range registry.List() {
		_, batchID, err := svc.NotifyCase(reviewCase.ID, "oncall-channel")
		if err != nil {
			fail(err)
		}
		fmt.Printf("案件 %s 通知已写入批次 %s\n", reviewCase.ID, batchID)
	}

	fmt.Println("\n== 3. 配置租约与权限并指派负责人 ==")
	gd.Grant("alice", "case.own")
	gd.Grant("alice", "task.recover")
	gd.PutLease(guard.Lease{Resource: "res-payment-1", Holder: "alice", ExpiresAt: base.Add(time.Hour)})
	gd.PutLease(guard.Lease{Resource: "res-payment-2", Holder: "alice", ExpiresAt: base.Add(time.Hour)})
	gd.PutLease(guard.Lease{Resource: "res-inventory-1", Holder: "alice", ExpiresAt: base.Add(-time.Minute)})

	firstCase := registry.List()[0]
	_, batchID, err := svc.AssignOwner(firstCase.ID, "alice", "dispatcher")
	if err != nil {
		fail(err)
	}
	fmt.Printf("案件 %s 负责人 alice，指派写入批次 %s\n", firstCase.ID, batchID)

	fmt.Println("\n== 4. 分别恢复任务，恢复前核对租约与权限 ==")
	var secondCase *domain.ReviewCase
	for _, reviewCase := range registry.List() {
		if reviewCase.Key.RootRequest == "root-88" {
			secondCase = reviewCase
		}
	}
	_, _, err = svc.AssignOwner(secondCase.ID, "alice", "dispatcher")
	if err != nil {
		fail(err)
	}

	for _, taskID := range []string{"task-1", "task-2"} {
		result, err := svc.RecoverTask(firstCase.ID, taskID, "alice")
		if err != nil {
			fail(err)
		}
		if result.Denied {
			fmt.Printf("任务 %s 恢复被拒绝：%s\n", taskID, result.Reason)
			continue
		}
		fmt.Printf("任务 %s 已恢复；同案件其他任务保持原状\n", taskID)
	}

	denied, err := svc.RecoverTask(secondCase.ID, "task-3", "alice")
	if err != nil {
		fail(err)
	}
	if denied.Denied {
		fmt.Printf("任务 task-3 恢复被拒绝：%s（执行记录保留拒绝原因）\n", denied.Reason)
	}

	fmt.Println("\n== 5. 恢复不自动关闭，逐任务显式关闭 ==")
	updated, batchID, err := svc.CloseTask(firstCase.ID, "task-1", "alice", "manual verification passed")
	if err != nil {
		fail(err)
	}
	fmt.Printf("任务 task-1 关闭结果写入批次 %s\n", batchID)
	for taskID, task := range updated.Tasks {
		fmt.Printf("  - 任务 %s 状态 %s\n", taskID, task.Status)
	}

	fmt.Println("\n== 6. 复核队列最终状态 ==")
	for _, reviewCase := range registry.List() {
		fmt.Printf("案件 %s 队列状态 %s\n", reviewCase.ID, reviewCase.Status())
		for taskID, task := range reviewCase.Tasks {
			fmt.Printf("  - 任务 %s 状态 %s 执行记录条目 %d\n", taskID, task.Status, len(reviewCase.History))
		}
	}

	batches, err := st.ReadBatches()
	if err != nil {
		fail(err)
	}
	fmt.Printf("\nJSON 批次文件目录 %s，共 %d 个批次\n", *dataDir, len(batches))
	for _, batch := range batches {
		fmt.Printf("  - %s: 通知 %d 指派 %d 关闭 %d\n",
			batch.ID, len(batch.Notifications), len(batch.Owners), len(batch.Closures))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "fatal:", err)
	os.Exit(1)
}
