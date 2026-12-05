package budget_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"budgetguard/internal/budget"
)

// fakeTool 是测试用脚本工具。
type fakeTool struct {
	spec        budget.ToolSpec
	tokens      int64
	calls       int64
	tokenFunc   func(n int) int64
	fail        bool
	delay       time.Duration
	mu          sync.Mutex
	invocations int
}

func (t *fakeTool) run(ctx context.Context) (budget.ToolOutput, error) {
	if t.delay > 0 {
		timer := time.NewTimer(t.delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return budget.ToolOutput{}, ctx.Err()
		case <-timer.C:
		}
	}
	t.mu.Lock()
	t.invocations++
	n := t.invocations
	t.mu.Unlock()
	if t.fail {
		return budget.ToolOutput{}, errors.New("fake tool boom")
	}
	tokens := t.tokens
	if t.tokenFunc != nil {
		tokens = t.tokenFunc(n)
	}
	calls := t.calls
	if calls == 0 {
		calls = 1
	}
	return budget.ToolOutput{Tokens: tokens, DurationMS: 1, ToolCalls: calls}, nil
}

func (t *fakeTool) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.invocations
}

type fakeProvider struct {
	tools map[string]*fakeTool
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{tools: map[string]*fakeTool{
		"work": {spec: budget.ToolSpec{
			Name: "work", SideEffect: budget.SideEffectMutating,
			EstimatedTokens: 100, EstimatedDuration: 10, EstimatedToolCalls: 1,
		}, tokens: 100, calls: 1},
		"costly": {spec: budget.ToolSpec{
			Name: "costly", SideEffect: budget.SideEffectMutating,
			EstimatedTokens: 100, EstimatedDuration: 10, EstimatedToolCalls: 1,
		}, tokens: 100, calls: 1},
		"probe": {spec: budget.ToolSpec{
			Name: "probe", SideEffect: budget.SideEffectNone,
			EstimatedTokens: 0, EstimatedDuration: 5, EstimatedToolCalls: 1,
		}, tokens: 0, calls: 1},
		"tick": {spec: budget.ToolSpec{
			Name: "tick", SideEffect: budget.SideEffectNone,
			EstimatedTokens: 1, EstimatedDuration: 1, EstimatedToolCalls: 1,
		}, tokens: 1, calls: 1},
		"bulk": {spec: budget.ToolSpec{
			Name: "bulk", SideEffect: budget.SideEffectMutating,
			EstimatedTokens: 100, EstimatedDuration: 10, EstimatedToolCalls: 3,
		}, tokens: 100, calls: 3},
	}}
}

func (p *fakeProvider) Spec(name string) (budget.ToolSpec, bool) {
	t, ok := p.tools[name]
	if !ok {
		return budget.ToolSpec{}, false
	}
	return t.spec, true
}

func (p *fakeProvider) Invoke(ctx context.Context, name string, _ map[string]any) (budget.ToolOutput, error) {
	t, ok := p.tools[name]
	if !ok {
		return budget.ToolOutput{}, &budget.APIError{Status: 404, Code: budget.CodeUnknownTool}
	}
	return t.run(ctx)
}

func newTestGuard(t *testing.T) (*budget.Guard, *fakeProvider) {
	t.Helper()
	store, err := budget.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	provider := newFakeProvider()
	return budget.NewGuard(store, provider), provider
}

func mustCreateTask(t *testing.T, g *budget.Guard, limits budget.Limits) *budget.Task {
	t.Helper()
	tt, err := g.CreateTask(budget.CreateTaskInput{Name: "test", Limits: limits})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return tt
}

func mustSubtask(t *testing.T, g *budget.Guard, taskID, name string) *budget.Subtask {
	t.Helper()
	_, st, err := g.CreateSubtask(taskID, name)
	if err != nil {
		t.Fatalf("CreateSubtask: %v", err)
	}
	return st
}

func invokeOK(t *testing.T, g *budget.Guard, taskID, subID, tool, reqID string) *budget.InvokeOutcome {
	t.Helper()
	out, err := g.Invoke(context.Background(), taskID, budget.InvokeInput{
		SubtaskID: subID, Tool: tool, RequestID: reqID,
	})
	if err != nil {
		t.Fatalf("Invoke(%s): %v", reqID, err)
	}
	if !out.Allowed {
		t.Fatalf("Invoke(%s) unexpectedly denied: %s %s", reqID, out.Check.Code, out.Check.Reason)
	}
	return out
}

func TestAccumulationPerSubtask(t *testing.T) {
	g, p := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 100000, MaxDurationMS: 100000, MaxToolCalls: 100})
	s1 := mustSubtask(t, g, task.ID, "子任务一")
	s2 := mustSubtask(t, g, task.ID, "子任务二")

	invokeOK(t, g, task.ID, s1.ID, "work", "w1")
	invokeOK(t, g, task.ID, s1.ID, "work", "w2")
	invokeOK(t, g, task.ID, s2.ID, "work", "w3")
	if _, _, err := g.ReportUsage(task.ID, budget.ReportUsageInput{
		SubtaskID: s1.ID, RequestID: "r1", PromptTokens: 50, CompletionTokens: 50, DurationMS: 20,
	}); err != nil {
		t.Fatalf("ReportUsage: %v", err)
	}

	got, err := g.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := subtaskByName(got, s1.ID)
	b := subtaskByName(got, s2.ID)
	if a.Usage.Tokens != 300 || a.Usage.ToolCalls != 2 || a.Usage.DurationMS == 0 {
		t.Fatalf("s1 累计错误: %+v", a.Usage)
	}
	if b.Usage.Tokens != 100 || b.Usage.ToolCalls != 1 {
		t.Fatalf("s2 累计错误: %+v", b.Usage)
	}
	total := got.SettledUsage()
	if total.Tokens != 400 || total.ToolCalls != 3 {
		t.Fatalf("任务汇总错误: %+v", total)
	}
	if got.QuotaView().Remaining.Tokens != 99600 {
		t.Fatalf("剩余额度错误: %+v", got.QuotaView().Remaining)
	}
	for _, c := range got.Checks {
		if c.Pause.Path == "" || !strings.Contains(c.Pause.Path, task.ID) {
			t.Fatalf("校验记录缺少暂停入口: %+v", c.Pause)
		}
	}
	for _, cb := range got.Callbacks {
		if cb.Pause.Path == "" || cb.Quota.Remaining.Tokens < 0 {
			t.Fatalf("回传记录缺少剩余额度/暂停入口: %+v", cb)
		}
	}
	if p.tools["work"].count() != 3 {
		t.Fatalf("mock 实际执行次数应为 3，实际 %d", p.tools["work"].count())
	}
}

func TestCapBlocksMutatingAndAllowsFinalization(t *testing.T) {
	g, p := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 250})
	s1 := mustSubtask(t, g, task.ID, "s1")

	invokeOK(t, g, task.ID, s1.ID, "costly", "c1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c2")

	c3, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "c3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c3.Allowed || c3.Check.Code != budget.CodeTokenExceeded {
		t.Fatalf("第三次高成本调用应被 token 上限拒绝, got allowed=%v code=%s", c3.Allowed, c3.Check.Code)
	}
	if c3.Overrun == nil || c3.Overrun.Kind != budget.OverrunBudgetDenial {
		t.Fatalf("应记录 budget_denial 超额来源: %+v", c3.Overrun)
	}
	if c3.Task.State != budget.StateExhausted {
		t.Fatalf("触顶后状态应为 exhausted, got %s", c3.Task.State)
	}

	rogue, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "rogue",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rogue.Allowed || rogue.Check.Code != budget.CodeFinalizationOnly ||
		rogue.Overrun == nil || rogue.Overrun.Kind != budget.OverrunBypassAttempt {
		t.Fatalf("上限后高成本调用应被 finalization_only 拦截并记 bypass_attempt, got %+v", rogue.Check)
	}

	probe := invokeOK(t, g, task.ID, s1.ID, "probe", "p-final")
	if probe.Callback.Phase != "finalization" {
		t.Fatalf("上限后只读探针应标记 finalization, got %s", probe.Callback.Phase)
	}
	if p.tools["costly"].count() != 2 {
		t.Fatalf("被拒高成本调用不得到达 mock，实际执行 %d 次", p.tools["costly"].count())
	}

	finalTask, err := g.FinalizeTask(task.ID, "收尾")
	if err != nil {
		t.Fatal(err)
	}
	if finalTask.State != budget.StateFinalized || finalTask.FinalReport == nil {
		t.Fatalf("收尾状态/报告错误: %+v", finalTask.State)
	}
	after, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "probe", RequestID: "after-final",
	})
	if err != nil {
		t.Fatal(err)
	}
	if after.Allowed || after.Check.Code != budget.CodeTaskFinalized {
		t.Fatalf("终态后调用应被 task_finalized 拒绝, got %+v", after.Check)
	}

	overruns, err := g.Store().ListOverruns(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(overruns) != 2 {
		t.Fatalf("应有 2 条超额来源（budget_denial+bypass_attempt），实际 %d", len(overruns))
	}
	if finalTask.FinalReport.OverrunCount != 2 {
		t.Fatalf("收尾报告超额计数应为 2，实际 %d", finalTask.FinalReport.OverrunCount)
	}
}

func TestPauseOverlayAndStickyExhausted(t *testing.T) {
	g, _ := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 250})
	s1 := mustSubtask(t, g, task.ID, "s1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c1")
	invokeOK(t, g, task.ID, s1.ID, "costly", "c2")
	c3, _ := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "costly", RequestID: "c3",
	})
	if c3.Task.State != budget.StateExhausted {
		t.Fatal("前置：应已 exhausted")
	}

	paused, err := g.PauseTask(task.ID, "人工暂停")
	if err != nil {
		t.Fatal(err)
	}
	if paused.State != budget.StatePaused || paused.PrePauseState != budget.StateExhausted {
		t.Fatalf("暂停应记录前置 exhausted, got state=%s pre=%s", paused.State, paused.PrePauseState)
	}
	blocked, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "probe", RequestID: "p-pause",
	})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Allowed || blocked.Check.Code != budget.CodeTaskPaused {
		t.Fatalf("暂停期间应拒绝调用, got %+v", blocked.Check)
	}
	resumed, err := g.ResumeTask(task.ID, "恢复")
	if err != nil {
		t.Fatal(err)
	}
	if resumed.State != budget.StateExhausted {
		t.Fatalf("恢复后必须保持 exhausted 闸门（粘性），got %s", resumed.State)
	}

	// 健康任务暂停/恢复应回到 active。
	healthy := mustCreateTask(t, g, budget.Limits{MaxTokens: 100000})
	hs := mustSubtask(t, g, healthy.ID, "h")
	hp, err := g.PauseTask(healthy.ID, "暂停健康任务")
	if err != nil {
		t.Fatal(err)
	}
	if hp.PrePauseState != budget.StateActive {
		t.Fatalf("健康任务暂停前置状态应为 active, got %s", hp.PrePauseState)
	}
	hr, err := g.ResumeTask(healthy.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if hr.State != budget.StateActive {
		t.Fatalf("健康任务恢复后应为 active, got %s", hr.State)
	}
	_ = hs
}

func TestUnknownToolReturns404(t *testing.T) {
	g, _ := newTestGuard(t)
	task := mustCreateTask(t, g, budget.Limits{MaxTokens: 1000})
	s1 := mustSubtask(t, g, task.ID, "s1")
	_, err := g.Invoke(context.Background(), task.ID, budget.InvokeInput{
		SubtaskID: s1.ID, Tool: "not.exists", RequestID: "x",
	})
	var ae *budget.APIError
	if !errors.As(err, &ae) || ae.Status != 404 || ae.Code != budget.CodeUnknownTool {
		t.Fatalf("未知工具应返回 404 unknown_tool, got %v", err)
	}
}

func subtaskByName(t *budget.Task, id string) *budget.Subtask {
	for _, st := range t.Subtasks {
		if st.ID == id {
			return st
		}
	}
	return nil
}
