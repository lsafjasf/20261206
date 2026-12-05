package replan

import (
	"testing"
	"time"
)

func reconPlans() (*Plan, *Plan) {
	v1 := &Plan{Version: "v1", RunID: "r", Steps: []Step{
		{ID: "read-keep", Kind: StepRead, Scope: "db:read", Targets: []string{"sales"}},
		{ID: "read-change", Kind: StepRead, Scope: "fs:read", Targets: []string{"old.csv"}},
		{ID: "write-gone", Kind: StepWrite, Scope: "fs:write", Targets: []string{"old.pdf"}, DependsOn: []string{"read-keep"}},
		{ID: "write-lock", Kind: StepWrite, Scope: "db:write", Targets: []string{"locked"}, Locked: true},
		{ID: "pending-gone", Kind: StepWrite, Scope: "net:fetch"},
	}}
	v2 := &Plan{Version: "v2", RunID: "r", Steps: []Step{
		{ID: "read-keep", Kind: StepRead, Scope: "db:read", Targets: []string{"sales"}},
		{ID: "read-change", Kind: StepRead, Scope: "fs:read", Targets: []string{"new.csv"}},
		{ID: "read-new", Kind: StepRead, Scope: "fs:read", Targets: []string{"week.csv"}},
	}}
	return v1, v2
}

func decisionMap(snap *Snapshot) map[string]Decision {
	out := map[string]Decision{}
	for _, d := range snap.Decisions {
		out[d.StepID] = d
	}
	return out
}

func TestReconcileSelectiveRevocationAndPreservedReads(t *testing.T) {
	v1, v2 := reconPlans()
	now := time.Now()
	cp := &Checkpoint{RunID: "r", Nodes: map[string]NodeRecord{
		"read-keep":    {StepID: "read-keep", State: NodeDone, ExecVersion: "v1", Output: "sales=1", FinishedAt: &now},
		"read-change":  {StepID: "read-change", State: NodeDone, ExecVersion: "v1", Output: "old csv", FinishedAt: &now},
		"write-gone":   {StepID: "write-gone", State: NodeDone, ExecVersion: "v1", Output: "written", SideEffectID: "se-1", FinishedAt: &now},
		"write-lock":   {StepID: "write-lock", State: NodeDone, ExecVersion: "v1", Output: "locked write", FinishedAt: &now},
		"pending-gone": {StepID: "pending-gone", State: NodePending},
	}}
	az := NewPermissionStore()
	az.Seed("db:read", "fs:read", "fs:write", "db:write", "net:fetch")
	rec := Reconcile(v1, v2, cp, nil, az, now)
	dm := decisionMap(&rec.Snapshot)

	if dm["read-keep"].Action != ActionPreserve {
		t.Errorf("未变更的已完成读取应 Preserve，得到 %s", dm["read-keep"].Action)
	}
	if !contains(rec.Snapshot.PreservedReads, "read-keep") {
		t.Errorf("PreservedReads 应包含 read-keep: %v", rec.Snapshot.PreservedReads)
	}
	if dm["read-change"].Action != ActionReread {
		t.Errorf("定义变更的已完成读取应 Reread，得到 %s", dm["read-change"].Action)
	}
	if dm["write-gone"].Action != ActionRevoke {
		t.Errorf("被移除的已完成写入应 Revoke，得到 %s", dm["write-gone"].Action)
	}
	if len(rec.NewRollbacks) != 1 || rec.NewRollbacks[0].StepID != "write-gone" || rec.NewRollbacks[0].Status != "pending" {
		t.Fatalf("应为 write-gone 生成 pending 回退点: %+v", rec.NewRollbacks)
	}
	if dm["write-lock"].Action != ActionLockConflict {
		t.Errorf("锁定写入被新计划移除应 LockConflict，得到 %s", dm["write-lock"].Action)
	}
	if dm["pending-gone"].Action != ActionCancel {
		t.Errorf("未开始且被移除的步骤应 Cancel，得到 %s", dm["pending-gone"].Action)
	}
	if dm["read-new"].Action != ActionExecute {
		t.Errorf("新增步骤应 Execute，得到 %s", dm["read-new"].Action)
	}
	if rec.Snapshot.Status != "awaiting_lock" {
		t.Errorf("存在锁定冲突时状态应为 awaiting_lock，得到 %s", rec.Snapshot.Status)
	}
	// 新旧依赖边都保留在快照中。
	if len(rec.Snapshot.OldDependencies) != 1 || rec.Snapshot.OldDependencies[0].Key() != "write-gone->read-keep" {
		t.Errorf("旧依赖边异常: %+v", rec.Snapshot.OldDependencies)
	}
}

func TestReconcilePermissionBlocksCompensation(t *testing.T) {
	v1 := &Plan{Version: "v1", RunID: "r", Steps: []Step{
		{ID: "write-gone", Kind: StepWrite, Scope: "fs:write", Targets: []string{"old.pdf"}},
	}}
	v2 := &Plan{Version: "v2", RunID: "r", Steps: []Step{
		{ID: "read-new", Kind: StepRead, Scope: "fs:read", Targets: []string{"week.csv"}},
	}}
	now := time.Now()
	cp := &Checkpoint{RunID: "r", Nodes: map[string]NodeRecord{
		"write-gone": {StepID: "write-gone", State: NodeDone, ExecVersion: "v1", SideEffectID: "se-1"},
	}}
	az := NewPermissionStore() // 无任何授权
	rec := Reconcile(v1, v2, cp, nil, az, now)
	dm := decisionMap(&rec.Snapshot)
	if dm["write-gone"].PermissionOK {
		t.Error("缺少 fs:write 权限时补偿决策应标记 PermissionOK=false")
	}
	if rec.Snapshot.Status != "awaiting_permission" {
		t.Errorf("权限不足时状态应为 awaiting_permission，得到 %s", rec.Snapshot.Status)
	}
	found := false
	for _, b := range rec.Snapshot.Blockers {
		if b.Kind == "permission" && b.StepID == "write-gone" {
			found = true
		}
	}
	if !found {
		t.Errorf("应记录权限 blocker: %+v", rec.Snapshot.Blockers)
	}
}

func TestReconcileLockedUnchangedKept(t *testing.T) {
	v1 := &Plan{Version: "v1", RunID: "r", Steps: []Step{
		{ID: "lk", Kind: StepRead, Scope: "fs:read", Targets: []string{"c.json"}, Locked: true},
	}}
	v2 := &Plan{Version: "v2", RunID: "r", Steps: []Step{
		{ID: "lk", Kind: StepRead, Scope: "fs:read", Targets: []string{"c.json"}, Locked: true},
	}}
	cp := &Checkpoint{RunID: "r", Nodes: map[string]NodeRecord{
		"lk": {StepID: "lk", State: NodeDone, Output: "cfg"},
	}}
	locks := []Lock{{ID: "lock-1", RunID: "r", StepID: "lk", Active: true, CreatedAt: time.Now()}}
	rec := Reconcile(v1, v2, cp, locks, NewPermissionStore(), time.Now())
	dm := decisionMap(&rec.Snapshot)
	if dm["lk"].Action != ActionLockKeep {
		t.Errorf("未变更的锁定步骤应 LockKeep，得到 %s", dm["lk"].Action)
	}
	if rec.Snapshot.Status != "reconciled" {
		t.Errorf("无冲突应 reconciled，得到 %s", rec.Snapshot.Status)
	}
}

func contains(list []string, want string) bool {
	for _, x := range list {
		if x == want {
			return true
		}
	}
	return false
}
