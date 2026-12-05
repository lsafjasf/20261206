package migrate

import (
	"testing"
	"time"

	"vectormigrate/internal/index"
)

func TestPartialFailureThenRetryCutoverRollback(t *testing.T) {
	orch, _ := newTestOrch(t, true)

	plan, err := orch.Plan(PlanRequest{
		RunID: "flow-run", BatchSize: 2, FailShards: []string{"shard-2"}, WindowSeconds: 600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.BatchCount != 3 {
		t.Fatalf("batch count = %d", plan.BatchCount)
	}

	run, err := orch.Run()
	if err != nil {
		t.Fatal(err)
	}
	if run.Counts.ShardsFailed != 1 || run.Counts.ShardsMigrated != 5 {
		t.Fatalf("unexpected partial counts: %+v", run.Counts)
	}
	if run.Batches[1].Status != StatusFailed {
		t.Fatalf("batch-2 should fail, got %s", run.Batches[1].Status)
	}

	oldQuery := orch.EvaluateQuery(QueryRequest{QueryID: "q-old-d8-01", TopK: 3, Repetitions: 2, Seed: 1})
	if !oldQuery.OK || oldQuery.ActiveVersion != index.V1 {
		t.Fatalf("old index must keep serving during partial failure: %+v", oldQuery)
	}
	if oldQuery.SourceSnapshot.ID != OldSnapshotID || !oldQuery.SnapshotBound {
		t.Fatalf("pre-expansion result not bound to old snapshot: %+v", oldQuery.SourceSnapshot)
	}
	if oldQuery.Matches[0].ID != "vec-old-d8-0001" {
		t.Fatalf("unexpected top hit %s", oldQuery.Matches[0].ID)
	}

	crossDim := orch.EvaluateQuery(QueryRequest{QueryID: "q-new-d32-01"})
	if crossDim.OK || crossDim.ErrorCode != "dimension_mismatch" || crossDim.ActiveVersion != index.V1 {
		t.Fatalf("cross-dimension query must be rejected on active v1: %+v", crossDim)
	}

	if _, err := orch.Cutover("early"); !isFaultCode(err, "migration_not_complete") {
		t.Fatalf("cutover during partial failure must be guarded, got %v", err)
	}

	retry, err := orch.Retry()
	if err != nil {
		t.Fatal(err)
	}
	if retry.Counts.ShardsFailed != 0 || retry.Counts.ShardsMigrated != 6 {
		t.Fatalf("retry should recover all shards: %+v", retry.Counts)
	}
	view := orch.StateView()
	shard2 := findShardState(view.Shards, "shard-2")
	if shard2 == nil || shard2.Attempts != 2 || shard2.State != StatusMigrated {
		t.Fatalf("shard-2 should have 2 attempts and migrated: %+v", shard2)
	}

	cut, err := orch.Cutover("flow cutover")
	if err != nil {
		t.Fatal(err)
	}
	if cut.ActiveVersion != index.V2 || cut.RollbackWindow.Status != StatusOpen {
		t.Fatalf("cutover state wrong: %+v", cut)
	}
	newQuery := orch.EvaluateQuery(QueryRequest{QueryID: "q-new-d32-01", TopK: 3, Repetitions: 2, Seed: 2})
	if !newQuery.OK || newQuery.ActiveVersion != index.V2 || newQuery.SourceSnapshot.ID != NewSnapshotID {
		t.Fatalf("v2 query should bind new snapshot: %+v", newQuery)
	}
	d8AfterCut := orch.EvaluateQuery(QueryRequest{QueryID: "q-old-d8-01"})
	if d8AfterCut.OK || d8AfterCut.ErrorCode != "dimension_mismatch" {
		t.Fatalf("d8 query after cutover must not fall back to v1: %+v", d8AfterCut)
	}

	rb, err := orch.Rollback("flow rollback")
	if err != nil {
		t.Fatal(err)
	}
	if rb.ActiveVersion != index.V1 || rb.RollbackWindow.Status != StatusUsed {
		t.Fatalf("rollback state wrong: %+v", rb)
	}
	for _, st := range rb.Shards {
		if st.Old.IndexVersion != index.V1 || st.Old.SourceSnapshot.ID != OldSnapshotID || st.Old.VectorCount != 18 {
			t.Fatalf("retained old value drifted for %s: %+v", st.ShardID, st.Old)
		}
	}
	afterRB := orch.EvaluateQuery(QueryRequest{QueryID: "q-old-d8-02", TopK: 3, Seed: 3})
	if !afterRB.OK || afterRB.SourceSnapshot.ID != OldSnapshotID {
		t.Fatalf("post-rollback query must rebind old snapshot: %+v", afterRB)
	}
	if _, err := orch.Rollback("duplicate"); !isFaultCode(err, "already_rolled_back") {
		t.Fatalf("duplicate rollback must be guarded, got %v", err)
	}
}

func TestRollbackWindowExpiryRejectsLateRollback(t *testing.T) {
	orch, _ := newTestOrch(t, true)
	if _, err := orch.Plan(PlanRequest{RunID: "expire", BatchSize: 2, WindowSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Cutover("cut"); err != nil {
		t.Fatal(err)
	}
	orch.clock.Advance(31 * time.Second)
	_, err := orch.Rollback("too late")
	if !isFaultCode(err, "rollback_window_closed") {
		t.Fatalf("late rollback must be rejected, got %v", err)
	}
	if orch.router.ActiveVersion() != index.V2 {
		t.Fatal("expired rollback must not change routing")
	}
	view := orch.StateView()
	if view.RollbackWindow.Status != StatusExpired {
		t.Fatalf("window should be marked expired, got %s", view.RollbackWindow.Status)
	}
}

func TestPlanRejectsUnknownFailShard(t *testing.T) {
	orch, _ := newTestOrch(t, true)
	_, err := orch.Plan(PlanRequest{FailShards: []string{"shard-99"}})
	if !isFaultCode(err, "invalid_request") {
		t.Fatalf("unknown fail shard must be invalid_request, got %v", err)
	}
}

func TestChecksumIndependentOfTimestamp(t *testing.T) {
	orch, _ := newTestOrch(t, true)
	ds, ok := orch.Mock().Dataset(NewSnapshotID)
	if !ok {
		t.Fatal("new dataset missing")
	}
	base := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	p1, err := BuildPlan("run-x", base, 1, 2, 1800, nil, orch.oldBind, orch.newBind, ds)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := BuildPlan("run-x", base.Add(99*time.Hour), 1, 2, 1800, nil, orch.oldBind, orch.newBind, ds)
	if err != nil {
		t.Fatal(err)
	}
	for i := range p1.Batches {
		if p1.Batches[i].Checksum != p2.Batches[i].Checksum {
			t.Fatalf("batch %d checksum depends on timestamp", i)
		}
	}
}

func TestConcurrentReadsAreSafe(t *testing.T) {
	orch, _ := newTestOrch(t, false)
	done := make(chan struct{})
	for i := 0; i < 12; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 20; j++ {
				_ = orch.Comparison()
				_ = orch.StateView()
				_ = orch.EvaluateQuery(QueryRequest{QueryID: "q-old-d8-01", Repetitions: 1})
			}
		}(i)
	}
	for i := 0; i < 12; i++ {
		<-done
	}
}
