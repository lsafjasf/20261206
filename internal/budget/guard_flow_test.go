package budget_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"budgetguard/internal/budget"
)

func TestTopUpBoundToTaskVersion(t *testing.T) {
	g, _ := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 100})
	s1 := mustSubtask(t, g, task.ID, "s1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c1") // 实际 100，恰好触顶

	current, err := g.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != budget.StateExhausted {
		t.Fatalf("恰好打满后应 exhausted, got %s", current.State)
	}

	// 过期版本追加：拒绝、留痕、任务版本与上限不变。
	stale, appr, err := g.TopUp(task.ID, budget.TopUpInput{
		ExpectedVersion: 1, Add: budget.Limits{MaxTokens: 1000}, Approver: "tester", Reason: "stale",
	})
	var ae *budget.APIError
	if !errors.As(err, &ae) || ae.Status != 409 || ae.Code != budget.CodeVersionConflict {
		t.Fatalf("过期版本追加应返回 409 version_conflict, got %v", err)
	}
	if appr == nil || appr.Decision != "rejected" || appr.BindingMatch {
		t.Fatalf("应落 rejected 且 BindingMatch=false 的人工记录: %+v", appr)
	}
	if stale.Version != current.Version || stale.Limits.MaxTokens != 100 {
		t.Fatalf("被拒追加不得改动任务, version=%d cap=%d", stale.Version, stale.Limits.MaxTokens)
	}
	approvals, _ := g.Store().ListApprovals(task.ID)
	if len(approvals) != 1 || approvals[0].Kind != budget.ApprovalTopUp {
		t.Fatalf("approvals.json 应有 1 条 topup 拒绝记录, got %+v", approvals)
	}

	// 基于最新版本追加：成功、版本递增、状态恢复 active。
	okTask, okAppr, err := g.TopUp(task.ID, budget.TopUpInput{
		ExpectedVersion: current.Version, Add: budget.Limits{MaxTokens: 1000},
		Approver: "ops", Reason: "核对后追加",
	})
	if err != nil {
		t.Fatalf("正确版本追加失败: %v", err)
	}
	if !okAppr.BindingMatch || okAppr.Decision != "approved" || okAppr.NewVersion != current.Version+1 {
		t.Fatalf("追加记录绑定信息错误: %+v", okAppr)
	}
	if okTask.Limits.MaxTokens != 1100 || okTask.State != budget.StateActive {
		t.Fatalf("追加后上限/状态错误: cap=%d state=%s", okTask.Limits.MaxTokens, okTask.State)
	}
	invokeOK(t, g, task.ID, s1.ID, "costly", "c2")

	// 负数追加被参数校验拒绝。
	_, _, err = g.TopUp(task.ID, budget.TopUpInput{
		ExpectedVersion: okTask.Version, Add: budget.Limits{MaxTokens: -1},
	})
	if !errors.As(err, &ae) || ae.Status != 400 {
		t.Fatalf("负数预算应返回 400, got %v", err)
	}
}

func TestReleaseOneShotWaiver(t *testing.T) {
	g, p := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 250})
	s1 := mustSubtask(t, g, task.ID, "s1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c2")
	c3, _ := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "cap-c",
	})
	if c3.Allowed || c3.Overrun == nil {
		t.Fatal("前置：cap-c 应被拒并产生 overrun")
	}
	overrunID := c3.Overrun.ID

	current, _ := g.GetTask(task.ID)
	_, badAppr, _, relErr := g.Release(task.ID, budget.ReleaseInput{
		ExpectedVersion: current.Version - 100, OverrunID: overrunID, Approver: "ops",
	})
	var ae *budget.APIError
	if !errors.As(relErr, &ae) || ae.Code != budget.CodeVersionConflict {
		t.Fatalf("过期版本放行应 409, got %v", relErr)
	}
	if badAppr == nil || badAppr.Decision != "rejected" {
		t.Fatalf("过期放行应留 rejected 记录: %+v", badAppr)
	}

	current, _ = g.GetTask(task.ID)
	_, appr, waiver, err := g.Release(task.ID, budget.ReleaseInput{
		ExpectedVersion: current.Version, OverrunID: overrunID,
		Approver: "ops-lin", Reason: "单次放行核对",
	})
	if err != nil {
		t.Fatalf("正确放行失败: %v", err)
	}
	if !appr.BindingMatch || waiver == nil || waiver.RequestID != "cap-c" ||
		waiver.Tool != "costly" || waiver.SubtaskID != s1.ID {
		t.Fatalf("waiver 绑定信息错误: appr=%+v waiver=%+v", appr, waiver)
	}

	// 用原 requestId + waiver 重试被放行的调用。
	released, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "cap-c", WaiverID: waiver.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !released.Allowed || released.Callback.WaiverID != waiver.ID {
		t.Fatalf("放行调用应成功并带 waiver, got %+v", released.Check)
	}
	overruns, _ := g.Store().ListOverruns(task.ID)
	var waiverOver *budget.OverrunSource
	for i := range overruns {
		if overruns[i].Kind == budget.OverrunWaiverOvershoot {
			waiverOver = &overruns[i]
		}
	}
	if waiverOver == nil || waiverOver.Excess != 50 || waiverOver.TaskID != task.ID {
		t.Fatalf("应记录 waiver_overshoot excess=50 且归属任务, got %+v", waiverOver)
	}
	if p.tools["costly"].count() != 3 {
		t.Fatalf("mock costly 应执行 3 次（c1,c2,放行），实际 %d", p.tools["costly"].count())
	}

	// waiver 已使用：换 requestId 复用同一凭证应被拒。
	reuse, _ := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "another", WaiverID: waiver.ID,
	})
	if reuse.Allowed || reuse.Check.Code != budget.CodeWaiverInvalid {
		t.Fatalf("已使用 waiver 复用应 waiver_invalid, got %+v", reuse.Check)
	}

	// 相同 requestId 重试走幂等回放，不再次执行。
	replay, _ := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "cap-c",
	})
	if !replay.Allowed || replay.Callback == nil || !replay.Callback.Duplicate {
		t.Fatalf("相同 requestId 应幂等回放, got %+v", replay)
	}
	if p.tools["costly"].count() != 3 {
		t.Fatalf("幂等回放不得再次执行工具，实际 %d", p.tools["costly"].count())
	}
}

func TestIdempotentRequestID(t *testing.T) {
	g, p := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 10000})
	s1 := mustSubtask(t, g, task.ID, "s1")
	first := invokeOK(t, g, task.ID, s1.ID, "tick", "dup")
	second := invokeOK(t, g, task.ID, s1.ID, "tick", "dup")
	if !second.Callback.Duplicate {
		t.Fatal("第二次相同 requestId 应标记 duplicate")
	}
	if first.Callback.ID != second.Callback.ID {
		t.Fatal("幂等回放应返回同一条回传记录 ID")
	}
	if p.tools["tick"].count() != 1 {
		t.Fatalf("工具只应执行一次, got %d", p.tools["tick"].count())
	}
	got, _ := g.GetTask(task.ID)
	if len(got.Callbacks) != 1 {
		t.Fatalf("回传记录应只有 1 条, got %d", len(got.Callbacks))
	}
}

func TestConcurrentReservationsEnforceCallCap(t *testing.T) {
	g, p := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 100000, MaxToolCalls: 20})
	s1 := mustSubtask(t, g, task.ID, "s1")

	var wg sync.WaitGroup
	errCh := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
				SubtaskID: s1.ID, Tool: "work", RequestID: "conc-" + strconv.Itoa(i),
			})
			if err != nil {
				errCh <- err
				return
			}
			if !out.Allowed {
				errCh <- &budget.APIError{Code: out.Check.Code, Message: "concurrent call denied"}
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("并发调用失败: %v", e)
	}
	if p.tools["work"].count() != 20 {
		t.Fatalf("20 个并发调用都应真实执行, got %d", p.tools["work"].count())
	}
	got, _ := g.GetTask(task.ID)
	if got.SettledUsage().ToolCalls != 20 {
		t.Fatalf("工具次数累计应为 20, got %d", got.SettledUsage().ToolCalls)
	}
	// 20 次恰好打满工具次数上限，状态已粘性进入 exhausted；
	// 第 21 次有副作用调用按收尾策略被 finalization_only 拦截。
	over, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "work", RequestID: "conc-over",
	})
	if err != nil {
		t.Fatal(err)
	}
	if over.Allowed || over.Check.Code != budget.CodeFinalizationOnly {
		t.Fatalf("触顶后第 21 次副作用调用应 finalization_only, got %+v", over.Check)
	}
}

func TestToolCallDimensionDenial(t *testing.T) {
	g, p := newTestGuard(t)
	// 工具次数上限 2，但 bulk 一次预估 3 次调用：active 校验直接命中 calls 维度。
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 100000, MaxToolCalls: 2})
	s1 := mustSubtask(t, g, task.ID, "s1")
	out, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "bulk", RequestID: "bulk-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Allowed || out.Check.Code != budget.CodeCallsExceeded || out.Check.Dimension != "toolCalls" {
		t.Fatalf("应命中 toolCalls 维度上限, got allowed=%v code=%s dim=%s",
			out.Allowed, out.Check.Code, out.Check.Dimension)
	}
	if p.tools["bulk"].count() != 0 {
		t.Fatal("被拒调用不得到达 mock")
	}
}

func TestPersistenceReloadAndArtifacts(t *testing.T) {
	dir := t.TempDir()
	store, err := budget.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	provider := newFakeProvider()
	g := budget.NewGuard(store, provider)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 250})
	s1 := mustSubtask(t, g, task.ID, "s1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c1")
	_, _ = g.PauseTask(task.ID, "pause before reload")
	before, err := g.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 模拟进程重启：用同一目录重建 Store/Guard。
	store2, err := budget.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	g2 := budget.NewGuard(store2, newFakeProvider())
	reloaded, err := g2.GetTask(task.ID)
	if err != nil {
		t.Fatalf("重启后读取任务失败: %v", err)
	}
	if reloaded.State != budget.StatePaused || reloaded.Version != before.Version {
		t.Fatalf("重载状态/版本不符: state=%s version=%d vs %d", reloaded.State, reloaded.Version, before.Version)
	}
	if len(reloaded.Callbacks) != 1 || len(reloaded.Checks) != 1 {
		t.Fatalf("重载后记录丢失: callbacks=%d checks=%d", len(reloaded.Callbacks), len(reloaded.Checks))
	}
	snaps, err := store2.ListSnapshots(task.ID)
	if err != nil || len(snaps) < 3 {
		t.Fatalf("快照应持久化（created/subtask/settled/paused）, err=%v n=%d", err, len(snaps))
	}
}
