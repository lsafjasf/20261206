package replan

import (
	"testing"
)

func TestSeedMockBuildsSnapshotAndEvidence(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	az := NewPermissionStore()
	if err := SeedMock(st, az); err != nil {
		t.Fatalf("SeedMock 失败: %v", err)
	}
	snaps := st.SnapshotsFor("mock-conflict")
	if len(snaps) != 1 {
		t.Fatalf("应生成 1 个快照，得到 %d", len(snaps))
	}
	snap := snaps[0]
	if snap.Status != "reconciled" {
		t.Errorf("seed 快照状态应为 reconciled，得到 %s", snap.Status)
	}
	if len(snap.Locks) != 1 || snap.Locks[0].StepID != "read-lock" {
		t.Errorf("重复锁定应去重为 1 条 read-lock: %+v", snap.Locks)
	}
	var wOldRB *RollbackPoint
	for i := range snap.RollbackPoints {
		if snap.RollbackPoints[i].StepID == "w-old" {
			wOldRB = &snap.RollbackPoints[i]
		}
	}
	if wOldRB == nil || wOldRB.Status != "compensated" {
		t.Errorf("seed 中已完成的 w-old 写入应在对账时立即补偿: %+v", wOldRB)
	}
	var late bool
	for _, ev := range st.EvidenceFor("mock-conflict") {
		if ev.Kind == "late_result" && ev.Disposition == "evidence_only" && ev.StepID == "w-down" {
			late = true
		}
	}
	if !late {
		t.Error("seed 应包含 w-down 的迟到旧结果证据")
	}
	// The seeded checkpoint preserves the completed read results.
	cp := st.LoadCheckpoint("mock-conflict")
	if cp.Nodes["read-a"].State != NodePreserved || cp.Nodes["read-a"].Output != "sales_total=42000" {
		t.Errorf("read-a 应被保留: %+v", cp.Nodes["read-a"])
	}
}
