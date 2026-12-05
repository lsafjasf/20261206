package replan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDedupSnapshotCollapsesDuplicates(t *testing.T) {
	now := time.Now()
	snap := Snapshot{
		ID: "snap-test", RunID: "r1",
		Changes: []Change{
			{Key: "v1|v2|a|changed", FromVersion: "v1", ToVersion: "v2", StepID: "a", Type: ChangeChanged},
			{Key: "v1|v2|a|changed", FromVersion: "v1", ToVersion: "v2", StepID: "a", Type: ChangeChanged}, // 重复
			{Key: "v1|v2|b|removed", FromVersion: "v1", ToVersion: "v2", StepID: "b", Type: ChangeRemoved},
		},
		RollbackPoints: []RollbackPoint{
			{ID: "rb-1", RunID: "r1", StepID: "w", PlanVersion: "v1", Action: "compensate"},
			{ID: "rb-1", RunID: "r1", StepID: "w", PlanVersion: "v1", Action: "compensate"}, // 重复 id
			{ID: "rb-2", RunID: "r1", StepID: "w2", PlanVersion: "v1", Action: "compensate"},
		},
		Locks: []Lock{
			{ID: "lock-1", RunID: "r1", StepID: "lk", Active: true, CreatedAt: now},
			{ID: "lock-1-dup", RunID: "r1", StepID: "lk", Active: true, CreatedAt: now.Add(time.Second)}, // 同步骤
			{ID: "lock-2", RunID: "r1", StepID: "other", Active: false, CreatedAt: now},                  // 已失效
		},
	}
	out := DedupSnapshot(snap)
	if len(out.Changes) != 2 {
		t.Errorf("变更去重后期望 2，得到 %d", len(out.Changes))
	}
	if len(out.RollbackPoints) != 2 {
		t.Errorf("回退点去重后期望 2，得到 %d", len(out.RollbackPoints))
	}
	if len(out.Locks) != 1 || out.Locks[0].StepID != "lk" {
		t.Errorf("锁定去重后期望仅 lk，得到 %+v", out.Locks)
	}
	if out.Dedup.ChangesDropped != 1 || out.Dedup.RollbacksDropped != 1 || out.Dedup.LocksDropped != 2 {
		t.Errorf("去重计数异常: %+v", out.Dedup)
	}
}

func TestSnapshotJSONFileIsDedupedAndReadable(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := DedupSnapshot(Snapshot{
		ID: "snap-file-1", RunID: "r-file", CreatedAt: time.Now(),
		FromVersion: "v1", ToVersion: "v2", Status: "reconciled",
		Changes: []Change{
			{Key: "k1", StepID: "a", Type: ChangeAdded},
			{Key: "k1", StepID: "a", Type: ChangeAdded},
		},
		Locks: []Lock{{ID: "l1", StepID: "a", Active: true}},
	})
	if err := st.AddSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshots", "snap-file-1.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("快照文件应存在: %v", err)
	}
	var onDisk Snapshot
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Changes) != 1 {
		t.Errorf("磁盘快照应已去重，changes=%d", len(onDisk.Changes))
	}
	if onDisk.Dedup.ChangesDropped != 1 {
		t.Errorf("磁盘快照应记录丢弃 1 条重复，得到 %+v", onDisk.Dedup)
	}
}
