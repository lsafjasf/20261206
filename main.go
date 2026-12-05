package main

import (
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"eventwake/domain"
	"eventwake/mocksource"
	"eventwake/scheduler"
	"eventwake/snapshot"
	"eventwake/store"
)

// fakeClock 是可手动推进的虚拟时钟，保证演示输出确定、可复现。
type fakeClock struct {
	t atomic.Int64
}

func newFakeClock(start time.Time) *fakeClock {
	c := &fakeClock{}
	c.t.Store(start.UnixNano())
	return c
}

func (c *fakeClock) Now() time.Time { return time.Unix(0, c.t.Load()) }
func (c *fakeClock) Advance(d time.Duration) time.Time {
	return time.Unix(0, c.t.Add(d.Nanoseconds()))
}

const dataDir = "data"

func main() {
	// 演示需要可重复运行：启动时清空上次运行产物（仅使用标准库）。
	if err := os.RemoveAll(dataDir); err != nil {
		fmt.Printf("清理 %s 失败: %v\n", dataDir, err)
	}

	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	st := store.New(dataDir)
	evidence := scheduler.NewEvidenceLog(dataDir + "/evidence.jsonl")
	cfg := scheduler.Config{
		TenantQuota: 2,
		QuotaWindow: 30 * time.Second,
		StarveAfter: 30 * time.Second,
		MaxTTL:      120 * time.Second,
	}
	sch := scheduler.New(cfg, clock.Now, st, evidence)
	src := mocksource.New(clock.Now)

	registerSubscriptions(src)

	fmt.Println("== 场景1：突发高优先级事件流 + 重复通知 ==")
	burst := src.Burst("evt-1", domain.PriorityHigh, domain.RiskHigh, 1)
	fmt.Printf("mock 突发通知 %d 条（含重复），逐条入队\n", len(burst))
	ingest(sch, burst)
	printQueue(sch)

	fmt.Println("\n== 场景2：不同风险等级的高优先级事件，验证风险排序 ==")
	ingest(sch, src.Burst("evt-2", domain.PriorityHigh, domain.RiskMedium, 0))
	ingest(sch, src.Burst("evt-3", domain.PriorityHigh, domain.RiskLow, 0))
	printQueue(sch)

	fmt.Println("\n== 场景3：租户配额约束下的唤醒（每租户每周期 2 次）==")
	dispatchAll(sch)

	fmt.Println("\n== 场景4：低优先级任务防饥饿（推进 31s 越过饥饿阈值）==")
	ingest(sch, src.Burst("evt-4", domain.PriorityLow, domain.RiskLow, 0))
	ingest(sch, src.Burst("evt-5", domain.PriorityHigh, domain.RiskLow, 0))
	clock.Advance(31 * time.Second)
	printQueue(sch)
	dispatchAll(sch)

	fmt.Println("\n== 场景5：积压快照与降级标记（保留旧值）==")
	rec := snapshot.NewRecorder(dataDir+"/backlog_snapshots.json", snapshot.Thresholds{
		MaxBacklog: 2,
		MaxWait:    20 * time.Second,
	})
	ingest(sch, src.Burst("evt-6", domain.PriorityHigh, domain.RiskMedium, 0))
	takeSnapshot(sch, rec)
	ingest(sch, src.Burst("evt-7", domain.PriorityHigh, domain.RiskHigh, 0))
	clock.Advance(25 * time.Second)
	takeSnapshot(sch, rec)

	fmt.Println("\n== 场景6：崩溃恢复，旧唤醒请求重新校验 ==")
	crashAndRecover(sch, src, st, evidence, cfg, clock)

	fmt.Println("\n全部运行证据与 JSON 记录已写入 data/ 目录。")
}
