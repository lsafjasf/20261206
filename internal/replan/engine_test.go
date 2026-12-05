package replan

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestConflictScenarioEndToEnd drives the scripted conflicting-plan mock:
// the in-flight write waits for reconciliation, the affected chain is revoked
// and compensated, completed reads are preserved, and late old results only
// become evidence.
func TestConflictScenarioEndToEnd(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	report, err := RunConflictScenario(context.Background(), st, NewPermissionStore())
	if err != nil {
		t.Fatalf("scenario 失败: %v", err)
	}

	wantCalls := []string{"read-a", "read-lock", "w-old", "read-b", "w-new"}
	if !reflect.DeepEqual(report.GatewayCalls, wantCalls) {
		t.Errorf("网关调用顺序异常:\n got %v\nwant %v", report.GatewayCalls, wantCalls)
	}
	if report.ReadACalls != 1 {
		t.Errorf("已完成读取 read-a 只能执行一次（保留结果），实际 %d", report.ReadACalls)
	}
	if report.ReadLockCalls != 1 {
		t.Errorf("锁定读取 read-lock 只能执行一次，实际 %d", report.ReadLockCalls)
	}
	if !report.StaleBlockedWrite {
		t.Error("旧下游写入 w-down 不应被派发")
	}
	if !report.WOldCompensated {
		t.Error("受影响的在途写入 w-old 应被补偿撤销")
	}
	if len(report.Compensations) != 1 || !strings.Contains(report.Compensations[0], "w-old") {
		t.Errorf("应恰好补偿 w-old 一次，得到 %v", report.Compensations)
	}
	if report.LateResultsReject != 2 {
		t.Errorf("两条迟到旧结果都应被拒为证据，实际拒绝 %d", report.LateResultsReject)
	}
	if report.SnapshotStatus != "reconciled" {
		t.Errorf("mock 权限齐全且锁定无冲突，快照状态应为 reconciled，得到 %s", report.SnapshotStatus)
	}
	if len(report.Locks) != 1 || report.Locks[0].StepID != "read-lock" {
		t.Errorf("重复锁定提交应去重为 1 条 read-lock，得到 %+v", report.Locks)
	}
	if !contains(report.PreservedReads, "read-a") {
		t.Errorf("read-a 应出现在 preserved_reads: %v", report.PreservedReads)
	}

	nodes := report.FinalNodes
	if nodes["read-a"].State != NodePreserved {
		t.Errorf("read-a 状态应为 preserved，得到 %s", nodes["read-a"].State)
	}
	if nodes["read-a"].Output != "scripted:read-a:ok" {
		t.Errorf("read-a 应保留原读取结果 scripted:read-a:ok，得到 %q", nodes["read-a"].Output)
	}
	if nodes["read-lock"].State != NodeDone {
		t.Errorf("锁定读取应保持 done，得到 %s", nodes["read-lock"].State)
	}
	if nodes["w-old"].State != NodeRevoked {
		t.Errorf("w-old 应为 revoked，得到 %s", nodes["w-old"].State)
	}
	if nodes["w-down"].State != NodeCancelled {
		t.Errorf("旧下游 w-down 应为 cancelled，得到 %s", nodes["w-down"].State)
	}
	if nodes["read-b"].State != NodeDone || nodes["w-new"].State != NodeDone {
		t.Errorf("新计划步骤 read-b/w-new 应完成: read-b=%s w-new=%s",
			nodes["read-b"].State, nodes["w-new"].State)
	}

	// The deduplicated snapshot is a real JSON file on disk.
	snapPath := filepath.Join(dir, "snapshots", report.SnapshotID+".json")
	data, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatalf("快照文件不存在: %v", err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Dedup.LocksAfter != 1 {
		t.Errorf("磁盘快照锁定去重后应为 1，得到 %d", snap.Dedup.LocksAfter)
	}
	if len(snap.OldDependencies) == 0 || len(snap.NewDependencies) == 0 {
		t.Errorf("快照应同时保留新旧依赖边: old=%d new=%d", len(snap.OldDependencies), len(snap.NewDependencies))
	}

	// Evidence contains the parked in-flight result plus both late results.
	if report.EvidenceCount < 3 {
		t.Errorf("证据记录应至少 3 条（在途旧结果+2 迟到），得到 %d", report.EvidenceCount)
	}

	// Reopen the store: state survives as JSON files.
	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := st2.SnapshotsFor(report.RunID); len(got) != 1 {
		t.Errorf("重开后应有 1 个快照，得到 %d", len(got))
	}
}

func TestRollbackRetriesAfterPermissionGrant(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	az := NewPermissionStore()
	gw := NewMockGateway()
	e := NewEngine(st, az, gw)
	az.Seed("fs:write")
	v1 := &Plan{Version: "v1", Goal: Goal{Text: "权限回退测试目标"}, Steps: []Step{
		{ID: "w1", Title: "写文件", Kind: StepWrite, Tool: "fs_write", Scope: "fs:write", Targets: []string{"/tmp/a.txt"}},
	}}
	if _, _, err := e.CreateRun(CreateRunRequest{ID: "perm-run", Operator: "t", Plan: v1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(context.Background(), "perm-run", "t"); err != nil {
		t.Fatal(err)
	}
	if len(gw.CallsSnapshot()) != 1 {
		t.Fatalf("初始运行应派发 w1 一次: %v", gw.CallsSnapshot())
	}

	// Revoke the write permission, then revise to a plan that removes w1.
	if _, err := az.Revoke("fs:write", "admin"); err != nil {
		t.Fatal(err)
	}
	v2 := &Plan{Version: "v2", Goal: Goal{Text: "权限回退后的新目标"}, Steps: []Step{
		{ID: "r1", Kind: StepRead, Scope: "fs:read", Targets: []string{"/tmp/b.txt"}},
	}}
	az.Seed("fs:read")
	snap, err := e.Revise("perm-run", ReviseRequest{Operator: "user", Plan: v2})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_permission" {
		t.Fatalf("权限不足时快照状态应为 awaiting_permission，得到 %s", snap.Status)
	}
	var rbID string
	for _, rb := range st.RollbacksFor("perm-run") {
		if rb.StepID == "w1" {
			rbID = rb.ID
			if rb.Status != "blocked_permission" {
				t.Errorf("回退点应挂起 blocked_permission，得到 %s", rb.Status)
			}
		}
	}
	if rbID == "" {
		t.Fatal("应存在 w1 回退点")
	}
	if len(gw.CompensationSnapshot()) != 0 {
		t.Errorf("权限不足时不得调用补偿: %v", gw.CompensationSnapshot())
	}

	// Retry while still denied.
	if _, err := e.ApplyRollback("perm-run", rbID, "admin"); !IsErrPermission(err) {
		t.Fatalf("未授权补偿应返回 ErrPermission，得到 %v", err)
	}
	// Grant and retry: compensation proceeds and the node is revoked.
	if _, err := az.Grant("fs:write", "admin"); err != nil {
		t.Fatal(err)
	}
	rb, err := e.ApplyRollback("perm-run", rbID, "admin")
	if err != nil {
		t.Fatalf("授权后补偿应成功: %v", err)
	}
	if rb.Status != "compensated" {
		t.Errorf("回退点应为 compensated，得到 %s", rb.Status)
	}
	if len(gw.CompensationSnapshot()) != 1 {
		t.Errorf("应调用一次补偿，得到 %v", gw.CompensationSnapshot())
	}
	cp := st.LoadCheckpoint("perm-run")
	if cp.Nodes["w1"].State != NodeRevoked {
		t.Errorf("w1 节点应为 revoked，得到 %s", cp.Nodes["w1"].State)
	}
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func IsErrPermission(err error) bool {
	return errors.Is(err, ErrPermission)
}
