package replan

import (
	"fmt"
	"time"
)

// MockScopes are the permissions granted by the local mock environment.
var MockScopes = []string{"db:read", "db:write", "fs:read", "fs:write", "net:fetch"}

// MockPlanV1 is the original plan: a monthly report built from sales plus a
// downstream cache write. The goal is later modified by the user.
func MockPlanV1() *Plan {
	return &Plan{
		Version:  "v1.0.0",
		Revision: 1,
		Source:   "mock",
		Goal: Goal{
			ID: "goal-monthly", Text: "生成月度销售报表并写入 /reports/monthly.pdf",
			Revision: 1, UpdatedBy: "user-lin",
		},
		Steps: []Step{
			{ID: "read-a", Title: "读取销售表", Kind: StepRead, Tool: "db_query", Scope: "db:read",
				Level: LevelStandard, Targets: []string{"sales"}, Provides: []string{"sales"}},
			{ID: "read-lock", Title: "读取报表配置（人工锁定）", Kind: StepRead, Tool: "fs_read", Scope: "fs:read",
				Level: LevelStandard, Targets: []string{"/data/report-config.json"}, Provides: []string{"config"},
				Locked: true, LockReason: "报表口径配置由人工锁定，任何版本都保留"},
			{ID: "w-old", Title: "写入月度报表", Kind: StepWrite, Tool: "fs_write", Scope: "fs:write",
				Level: LevelStandard, Targets: []string{"/reports/monthly.pdf"}, DependsOn: []string{"read-a"}},
			{ID: "w-down", Title: "刷新月度报表缓存", Kind: StepWrite, Tool: "db_exec", Scope: "db:write",
				Level: LevelStandard, Targets: []string{"report_cache_monthly"}, DependsOn: []string{"w-old"}},
		},
	}
}

// MockPlanV2 is the user's revised goal/plan: a weekly report from this
// week's orders, a new read and a new write; the monthly write chain is gone.
func MockPlanV2() *Plan {
	return &Plan{
		Version:  "v2.0.0",
		Revision: 2,
		Source:   "mock",
		Goal: Goal{
			ID: "goal-weekly", Text: "目标已修改：改用本周实时订单生成周报，写入 /reports/weekly.pdf，且不得覆盖月度报表",
			Revision: 2, UpdatedBy: "user-lin",
		},
		Steps: []Step{
			{ID: "read-a", Title: "读取销售表（核心口径）", Kind: StepRead, Tool: "db_query", Scope: "db:read",
				Level: LevelStandard, Targets: []string{"sales"}, Provides: []string{"sales"}},
			{ID: "read-lock", Title: "读取报表配置（人工锁定）", Kind: StepRead, Tool: "fs_read", Scope: "fs:read",
				Level: LevelStandard, Targets: []string{"/data/report-config.json"}, Provides: []string{"config"},
				Locked: true, LockReason: "报表口径配置由人工锁定，任何版本都保留"},
			{ID: "read-b", Title: "读取本周订单", Kind: StepRead, Tool: "fs_read", Scope: "fs:read",
				Level: LevelStandard, Targets: []string{"/data/orders_week.csv"}, Provides: []string{"orders_week"}},
			{ID: "w-new", Title: "写入周报", Kind: StepWrite, Tool: "fs_write", Scope: "fs:write",
				Level: LevelStandard, Targets: []string{"/reports/weekly.pdf"}, DependsOn: []string{"read-a", "read-b"}},
		},
	}
}

// SeedMock writes the static conflicting-plan sample into a fresh data dir:
// a partially executed v1 (completed reads + one applied write), a manual lock,
// the v2 goal revision with a reconciled deduped snapshot, and a late old
// result kept as evidence.
func SeedMock(st *Store, az *PermissionStore) error {
	az.Seed(MockScopes...)
	now := time.Now()
	runID := "mock-conflict"
	cp := Checkpoint{RunID: runID, Nodes: map[string]NodeRecord{
		"read-a":    {StepID: "read-a", State: NodeDone, ExecVersion: "v1.0.0", Output: "sales_total=42000", Attempts: 1, FinishedAt: &now},
		"read-lock": {StepID: "read-lock", State: NodeDone, ExecVersion: "v1.0.0", Output: "config={currency:CNY}", Attempts: 1, FinishedAt: &now},
		"w-old": {
			StepID: "w-old", State: NodeDone, ExecVersion: "v1.0.0",
			Output: "wrote /reports/monthly.pdf", Attempts: 1, SideEffectID: "se-mock-wold", FinishedAt: &now,
		},
		"w-down": {StepID: "w-down", State: NodePending},
	}}
	if err := st.SaveCheckpoint(cp); err != nil {
		return err
	}
	if err := st.AddSideEffect(SideEffect{
		ID: "se-mock-wold", RunID: runID, StepID: "w-old", PlanVersion: "v1.0.0",
		Tool: "fs_write", Kind: StepWrite, Scope: "fs:write", Target: "/reports/monthly.pdf",
		Targets: []string{"/reports/monthly.pdf"}, Action: "apply", Status: "applied",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	e := NewEngine(st, az, NewMockGateway())
	if _, _, err := e.CreateRun(CreateRunRequest{
		ID: runID, Operator: "mock", Plan: MockPlanV1(),
	}); err != nil {
		return err
	}
	if _, err := e.AddLock(runID, "read-lock", "报表口径配置人工锁定", "user-lin"); err != nil {
		return err
	}
	// Duplicate lock submission must collapse to the same active lock.
	if _, err := e.AddLock(runID, "read-lock", "重复提交的锁定", "user-lin"); err != nil {
		return err
	}
	snap, err := e.Revise(runID, ReviseRequest{
		GoalText: MockPlanV2().Goal.Text, Operator: "user-lin", Plan: MockPlanV2(),
	})
	if err != nil {
		return err
	}
	// A late old-version result arrives after reconciliation: evidence only.
	_, _ = e.SubmitResult(runID, ResultSubmission{
		StepID: "w-down", PlanVersion: "v1.0.0", Output: "late cache refresh", Operator: "old-agent",
	})
	fmt.Printf("mock 样例就绪：run=%s 快照=%s 状态=%s 变更=%d 锁=%d 回退点=%d\n",
		runID, snap.ID, snap.Status, len(snap.Changes), len(snap.Locks), len(snap.RollbackPoints))
	return nil
}
