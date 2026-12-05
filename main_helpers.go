package main

import (
	"errors"
	"fmt"

	"eventwake/domain"
	"eventwake/mocksource"
	"eventwake/scheduler"
	"eventwake/snapshot"
	"eventwake/store"
)

func registerSubscriptions(src *mocksource.Source) {
	src.Subscribe(mocksource.Subscription{TenantID: "t-a", AgentID: "agent-1", Priority: domain.PriorityHigh, Risk: domain.RiskHigh})
	src.Subscribe(mocksource.Subscription{TenantID: "t-a", AgentID: "agent-2", Priority: domain.PriorityHigh, Risk: domain.RiskLow})
	src.Subscribe(mocksource.Subscription{TenantID: "t-b", AgentID: "agent-3", Priority: domain.PriorityHigh, Risk: domain.RiskMedium})
	src.Subscribe(mocksource.Subscription{TenantID: "t-c", AgentID: "agent-4", Priority: domain.PriorityLow, Risk: domain.RiskLow})
}

func ingest(sch *scheduler.Scheduler, batch []domain.Notification) {
	for _, n := range batch {
		res, err := sch.Enqueue(n)
		switch {
		case errors.Is(err, scheduler.ErrDuplicate):
			fmt.Printf("  重复通知 event=%s agent=%s source=%s v%d -> 保留来源/状态/版本，不重复入队\n",
				n.Event.ID, n.Event.AgentID, n.Source, n.Event.Version)
		case err != nil:
			fmt.Printf("  入队失败 event=%s: %v\n", n.Event.ID, err)
		default:
			fmt.Printf("  入队 event=%s agent=%s tenant=%s 风险=%s 位置=%d 队列深度=%d\n",
				n.Event.ID, n.Event.AgentID, n.Event.TenantID, n.Event.Risk,
				res.QueuePosition, res.QueueDepth)
		}
	}
}

func printQueue(sch *scheduler.Scheduler) {
	order := sch.SnapshotOrder()
	fmt.Println("  当前决策顺序（队首 -> 队尾）：")
	for i, r := range order {
		fmt.Printf("    %d. %s tenant=%s agent=%s 优先级=%s 风险=%s v%d\n",
			i+1, r.EventID, r.TenantID, r.AgentID, r.Priority, r.Risk, r.Version)
	}
}

func dispatchAll(sch *scheduler.Scheduler) {
	for {
		req, ok := sch.Next()
		if !ok {
			fmt.Println("  本轮无可唤醒请求（队列空或配额耗尽）")
			return
		}
		fmt.Printf("  唤醒 %s tenant=%s agent=%s 优先级=%s 风险=%s source=%s v%d\n",
			req.EventID, req.TenantID, req.AgentID, req.Priority, req.Risk, req.Source, req.Version)
	}
}

func takeSnapshot(sch *scheduler.Scheduler, rec *snapshot.Recorder) {
	b := sch.ComputeBacklog()
	snap, err := rec.Record(b)
	if err != nil {
		fmt.Printf("  快照写入失败: %v\n", err)
		return
	}
	fmt.Printf("  快照#%d 积压=%d 高优=%d 低优=%d 饥饿=%d 最久等待=%dms 降级=%v(%s)\n",
		snap.Sequence, snap.Current.Total, snap.Current.HighPriority, snap.Current.LowPriority,
		snap.Current.StarvedLow, snap.Current.OldestWaitMillis, snap.Degrade.Active, snap.Degrade.Reason)
	if snap.Previous != nil {
		fmt.Printf("    保留旧快照: 积压=%d 降级旧值=%v\n",
			snap.Previous.Total, snap.PreviousDegrade != nil && snap.PreviousDegrade.Active)
	}
}

func crashAndRecover(sch *scheduler.Scheduler, src *mocksource.Source, st *store.Store, evidence *scheduler.EvidenceLog,
	cfg scheduler.Config, clock *fakeClock) {

	// 制造一个尚未唤醒的待处理请求，模拟崩溃时仍在排队。
	ingest(sch, src.Burst("evt-8", domain.PriorityHigh, domain.RiskHigh, 0))
	// 再制造一个低优先级请求，恢复后因订阅撤销而进入死信。
	ingest(sch, src.Burst("evt-9", domain.PriorityLow, domain.RiskLow, 0))

	// 恢复前让一个订阅失效，验证 stale 死信分支。
	src.Unsubscribe("t-c", "agent-4")

	// 新调度器实例模拟进程重启，从 JSON 重新加载并重新校验旧请求。
	restarted := scheduler.New(cfg, clock.Now, st, evidence)
	outcome, err := restarted.Recover(src)
	if err != nil {
		fmt.Printf("  恢复失败: %v\n", err)
		return
	}
	fmt.Printf("  重新校验通过 %d 条，拒绝 %d 条\n", len(outcome.Revalidated), len(outcome.Rejected))
	for _, rj := range outcome.Rejected {
		fmt.Printf("    拒绝 event=%s agent=%s 状态=%s 原因=%s source=%s v%d\n",
			rj.Request.EventID, rj.Request.AgentID, rj.Status, rj.Reason,
			rj.Request.Source, rj.Request.Version)
	}
	printQueue(restarted)
}
