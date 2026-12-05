// 命令 demo 在本地端到端演示待确认问题保留与差异处理流程。
package main

import (
	"fmt"
	"os"
	"time"

	"pendingq/internal/mock"
	"pendingq/internal/model"
	"pendingq/internal/service"
	"pendingq/internal/store"
)

const taskID = "task-mock-demo"

func main() {
	dataDir := "./demo-data"
	if len(os.Args) > 1 {
		dataDir = os.Args[1]
	}
	_ = os.RemoveAll(dataDir)

	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	clock := newClock(base)
	st, err := store.New(dataDir)
	must(err)
	svc, err := service.New(st, clock.now)
	must(err)

	task, err := svc.CreateTask(service.CreateTaskInput{
		ID:             taskID,
		Title:          "部署选型确认（本地 mock 场景）",
		TimeoutSeconds: 60 * 60,
	})
	must(err)

	fmt.Println("== 1) 创建任务与 v1 计划 ==")
	planV1, err := svc.AddPlan(service.AddPlanInput{
		TaskID: taskID,
		PlanID: "plan-task-mock-demo-v1",
		Title:  "计划 v1：数据库与缓存确认项",
		Questions: []service.PlanQuestionInput{
			{Key: "db.choice", Text: "主数据库选择哪一种？", Tags: []string{"db"}},
			{Key: "cache.choice", Text: "缓存组件选择哪一种？", Tags: []string{"cache"}},
		},
	})
	must(err)
	fmt.Printf("任务 %s：%s；%s 登记 %d 个问题\n\n", task.ID, task.Title, planV1.ID, len(planV1.QuestionIDs))

	fmt.Println("== 2) 提交计划修订（旧计划留存，任务版本递增）==")
	planV2, err := svc.AddPlan(service.AddPlanInput{
		TaskID: taskID,
		PlanID: "plan-task-mock-demo-v2",
		Title:  "计划 v2：新增数据库、缓存与部署区域确认项",
		Questions: []service.PlanQuestionInput{
			{Key: "deploy.region", Text: "部署区域选择哪里？", Tags: []string{"region"}},
			{Key: "log.level", Text: "日志级别如何设置？", Tags: []string{"ops"}},
			{Key: "auth.method", Text: "管理后台认证方式？", Tags: []string{"auth"}},
		},
	})
	must(err)
	updated, err := svc.GetTask(taskID)
	must(err)
	fmt.Printf("新计划 %s（v%d，%s）：%s；任务当前版本 v%d\n", planV2.ID, planV2.Version, planV2.Status, planV2.Title, updated.Version)
	plans, err := svc.ListPlans(taskID)
	must(err)
	for _, p := range plans {
		fmt.Printf("  - 计划 %s v%d [%s] 问题数=%d\n", p.ID, p.Version, p.Status, len(p.QuestionIDs))
	}

	clock.advance(30 * time.Minute)
	fmt.Println("\n== 3) 分段受理：一次回答多个分段（含含糊/冲突/跳过）==")
	result, err := svc.Intake(service.IntakeInput{
		TaskID:   taskID,
		BatchID:  "batch-mock-first-round",
		Version:  updated.Version,
		Segments: mock.FirstRoundSegments(),
	})
	must(err)
	for _, rcpt := range result.Receipts {
		line := fmt.Sprintf("  回执 %s #%d seg=%s q=%s caller=%s action=%s outcome=%s",
			rcpt.ID, rcpt.Index, rcpt.SegmentID, rcpt.QuestionKey, rcpt.Caller, rcpt.Action, rcpt.Outcome)
		if rcpt.Status != "" {
			line += fmt.Sprintf(" status=%s", rcpt.Status)
		}
		if rcpt.Value != "" {
			line += fmt.Sprintf(" value=%q", rcpt.Value)
		}
		if rcpt.Reason != "" {
			line += fmt.Sprintf(" reason=%q", rcpt.Reason)
		}
		if rcpt.DiffID != "" {
			line += " diff=" + rcpt.DiffID
		}
		fmt.Println(line)
	}
	b := result.Batch
	fmt.Printf("批次 %s 汇总：accepted=%d competing=%d rejected=%d diffs=%v\n",
		b.ID, b.Accepted, b.Competing, b.Rejected, b.DiffIDs)
	for _, d := range result.Diffs {
		printDiff(d)
	}

	clock.advance(15 * time.Minute)
	fmt.Println("\n== 4) 新一轮证据到达：只重开受影响问题 ==")
	ev1, err := svc.ApplyEvidence(service.EvidenceInput{
		TaskID: taskID, EvidenceID: "ev-db-driver", Key: "db.driver",
		TargetType: service.TargetQuestionKey, TargetValue: "db.choice",
		Summary: "驱动基准测试显示 PostgreSQL 兼容性更好", Version: updated.Version,
	})
	must(err)
	ev2, err := svc.ApplyEvidence(service.EvidenceInput{
		TaskID: taskID, EvidenceID: "ev-cache-driver", Key: "cache.driver",
		TargetType: service.TargetQuestionKey, TargetValue: "cache.choice",
		Summary: "缓存客户端只支持 Redis 7 协议", Version: ev1.Version,
	})
	must(err)
	ev3, err := svc.ApplyEvidence(service.EvidenceInput{
		TaskID: taskID, EvidenceID: "ev-region", Key: "region.available",
		TargetType: service.TargetTag, TargetValue: "region",
		Summary: "区域可用区清单更新", Version: ev2.Version,
	})
	must(err)
	for _, ev := range []*model.Evidence{ev1, ev2, ev3} {
		for _, m := range ev.Matched {
			flag := "重开=true（受新证据影响，按新版本重开）"
			if !m.Reopened {
				flag = "重开=false（问题本就处于待答队列，仅关联新证据）"
			}
			fmt.Printf("  - 问题 %s(%s) 命中 evidence_key:%s,target:%s:%s：原状态=%s %s\n",
				m.QuestionID, m.QuestionKey, ev.Key, ev.TargetType, ev.TargetValue, m.Before, flag)
		}
	}
	queue1, err := svc.PendingQueue(taskID)
	must(err)
	fmt.Printf("证据后待问队列（%d 项）：%v\n", len(queue1), keys(queue1))

	clock.advance(10 * time.Minute)
	fmt.Println("\n== 5) 人工消解 mock 差异（保留范围/状态/调用方）==")
	diffs, err := svc.ListDiffs(taskID)
	must(err)
	var vagueID, conflictID string
	for _, d := range diffs {
		switch d.Kind {
		case service.DiffVague:
			vagueID = d.ID
		case service.DiffConflict:
			conflictID = d.ID
		}
	}
	rcptVague, _, err := svc.ResolveDiff(service.ResolveDiffInput{TaskID: taskID, DiffID: vagueID, Value: "PostgreSQL", Caller: "human-oncall"})
	must(err)
	fmt.Printf("  - 消解 %s [vague]：db.choice -> %q（%s，回执 %s）\n", vagueID, "PostgreSQL", "human-oncall", rcptVague.ID)
	rcptConflict, _, err := svc.ResolveDiff(service.ResolveDiffInput{TaskID: taskID, DiffID: conflictID, Value: "cn-east", Caller: "human-ops"})
	must(err)
	fmt.Printf("  - 消解 %s [conflict]：deploy.region -> %q（%s，回执 %s）\n", conflictID, "cn-east", "human-ops", rcptConflict.ID)

	clock.advance(5 * time.Minute)
	fmt.Println("\n== 6) 对证据重开的缓存问题补交明确回答 ==")
	followup, err := svc.Intake(service.IntakeInput{
		TaskID:  taskID,
		BatchID: "batch-cache-followup",
		Version: ev3.Version,
		Segments: []service.Segment{
			mock.New("human-ops", "manual").Answer("human-cache-redis7", "cache.choice", "Redis 7"),
		},
	})
	must(err)
	for _, rcpt := range followup.Receipts {
		fmt.Printf("  回执 %s #%d seg=%s q=%s caller=%s action=%s outcome=%s status=%s value=%q\n",
			rcpt.ID, rcpt.Index, rcpt.SegmentID, rcpt.QuestionKey, rcpt.Caller, rcpt.Action, rcpt.Outcome, rcpt.Status, rcpt.Value)
	}

	fmt.Println("\n== 7) 恢复询问队列：已回答内容不再出现 ==")
	finalQueue, err := svc.PendingQueue(taskID)
	must(err)
	fmt.Printf("最终待问队列（%d 项）：%v\n", len(finalQueue), keys(finalQueue))
	again, err := svc.PendingQueue(taskID)
	must(err)
	fmt.Printf("再次拉取队列（%d 项，不产生重复问题）：%v\n", len(again), keys(again))

	fmt.Printf("\nJSON 留存目录：%s\n", dataDir)
	printFiles(dataDir)
	fmt.Println("\n演示完成：所有问题已闭环，JSON 留存与差异记录完整。")
}
