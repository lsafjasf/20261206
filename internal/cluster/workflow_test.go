package cluster

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dedupcluster/internal/model"
	"dedupcluster/internal/store"
)

func TestIdempotentResubmitAndContentConflict(t *testing.T) {
	svc, _ := newTestService(t)
	req := IngestRequest{
		ID: "x1", Text: "同一句评测文本", Lang: "zh", Perms: []string{"read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	}
	r1 := mustIngest(t, svc, req)
	r2 := mustIngest(t, svc, req)
	if !r2.Idempotent {
		t.Fatal("identical resubmit must be idempotent")
	}
	c, _ := svc.GetCluster(r1.ClusterID)
	if c.Version != 1 {
		t.Fatalf("idempotent resubmit bumped version to %d", c.Version)
	}
	bad := req
	bad.Text = "完全不同的另一句文本"
	_, err := svc.Ingest(bad)
	if !errors.Is(err, ErrDuplicateID) {
		t.Fatalf("different content same id expected ErrDuplicateID, got %v", err)
	}
}

func TestProposedClusterThenConfirmDecision(t *testing.T) {
	svc, clk := newTestService(t)
	mustIngest(t, svc, IngestRequest{
		ID: "w1", Text: "请帮我查询订单 10086 的物流状态", Lang: "zh", Perms: []string{"order:read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: false, Actor: "intake",
	})
	clk.advance(time.Second)
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "w2", Text: "查询订单 10086 的物流到哪了", Lang: "zh", Perms: []string{"order:read"},
		Source: src(model.SourceDataset, "order-corpus", ""), AutoDecide: false, Actor: "intake",
	})
	c, _ := svc.GetCluster(r2.ClusterID)
	if c.Status != model.ClusterProposed {
		t.Fatalf("expected proposed before decision, got %s", c.Status)
	}
	if w1 := mustGetSample(t, svc, "w1"); w1.Stage != model.StageClustered {
		t.Fatalf("w1 stage = %s want clustered", w1.Stage)
	}
	res, err := svc.Decide(c.ID, DecisionRequest{Actor: "reviewer-1", Action: "confirm", Notes: "确认代表"})
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if res.Cluster.Status != model.ClusterFinalized || res.Cluster.Version != 3 {
		t.Fatalf("after confirm status=%s version=%d", res.Cluster.Status, res.Cluster.Version)
	}
	last := res.Cluster.Events[len(res.Cluster.Events)-1]
	if last.Action != "decision_confirm" || last.Actor != "reviewer-1" {
		t.Fatalf("last event wrong: %+v", last)
	}
	if w1 := mustGetSample(t, svc, "w1"); w1.Stage != model.StageFinalized {
		t.Fatalf("w1 stage after decision = %s want finalized", w1.Stage)
	}
	m := map[string]model.MappingEntry{}
	for _, e := range svc.Mapping() {
		m[e.SampleID] = e
	}
	if m["w2"].Disposition != model.DispExcluded || m["w2"].ClusterVersion != 3 {
		t.Fatalf("mapping after confirm wrong: %+v", m["w2"])
	}
	if _, err := svc.Decide(c.ID, DecisionRequest{Action: "bogus"}); !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("unknown action expected ErrUnknownAction, got %v", err)
	}
}

func TestReassignRepresentativeRecordsSupersededReason(t *testing.T) {
	svc, _ := newTestService(t)
	mustIngest(t, svc, IngestRequest{
		ID: "r1", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceDataset, "corpus", ""), AutoDecide: true,
	})
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "r2", Text: "怎么重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	})
	cid := r2.ClusterID
	updated, err := svc.ReassignRepresentative(cid, "r2", "operator")
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if updated.RepresentativeID != "r2" {
		t.Fatalf("representative = %s want r2", updated.RepresentativeID)
	}
	byID := map[string]model.ClusterMember{}
	for _, m := range updated.Members {
		byID[m.SampleID] = m
	}
	if byID["r2"].Role != model.RoleRepresentative || byID["r2"].Disposition != model.DispRetained {
		t.Fatalf("r2 role wrong: %+v", byID["r2"])
	}
	if byID["r1"].Disposition != model.DispExcluded || byID["r1"].Reason != model.ReasonSuperseded {
		t.Fatalf("r1 should be superseded excluded: %+v", byID["r1"])
	}
	if updated.Version != 3 {
		t.Fatalf("version = %d want 3", updated.Version)
	}
	if _, err := svc.ReassignRepresentative(cid, "ghost", "op"); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("reassign ghost expected ErrMemberNotFound, got %v", err)
	}
}

func TestStatePersistsAndReloadsThenIncrementalWorks(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	clk := &testClock{t: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)}
	svc, err := New(st, WithClock(clk.now))
	if err != nil {
		t.Fatal(err)
	}
	mustIngest(t, svc, IngestRequest{
		ID: "z1", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceDataset, "zh", ""), AutoDecide: true,
	})
	mustIngest(t, svc, IngestRequest{
		ID: "z2", Text: "How do I reset my account password?", Lang: "en", Perms: []string{"account:read"},
		Source: src(model.SourceMock, "mock", "z1"), AutoDecide: true,
	})
	if _, err := svc.Decide(svc.Mapping()[0].ClusterID, DecisionRequest{Action: "split_variants", Actor: "op"}); err != nil {
		t.Fatalf("split before reload: %v", err)
	}

	st2, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc2, err := New(st2, WithClock(clk.now))
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(svc2.ListClusters()) != 2 {
		t.Fatalf("reloaded clusters = %d want 2 (original + split)", len(svc2.ListClusters()))
	}
	if len(svc2.Mapping()) != 2 {
		t.Fatalf("reloaded mappings = %d want 2", len(svc2.Mapping()))
	}
	if len(svc2.EvalSet()) != 2 {
		t.Fatalf("reloaded eval set = %d want 2", len(svc2.EvalSet()))
	}

	clk.advance(time.Hour)
	r := mustIngest(t, svc2, IngestRequest{
		ID: "z3", Text: "怎么重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	})
	if r.ClusterID == "" || r.Disposition != model.DispExcluded {
		t.Fatalf("post-reload incremental attach wrong: %+v", r)
	}

	st3, _ := store.New(dir)
	svc3, err := New(st3)
	if err != nil {
		t.Fatal(err)
	}
	if len(svc3.Mapping()) != 3 {
		t.Fatalf("third load mappings = %d want 3", len(svc3.Mapping()))
	}
	if _, err := svc3.GetCluster(r.ClusterID); err != nil {
		t.Fatalf("cluster with z3 missing after reload: %v", err)
	}
	if _, err := store.New(filepath.Join(dir, "nested")); err != nil {
		t.Fatalf("store path helper sanity: %v", err)
	}
}

func mustGetSample(t *testing.T, svc *Service, id string) *model.Sample {
	t.Helper()
	smp, err := svc.GetSample(id)
	if err != nil {
		t.Fatalf("GetSample(%s): %v", id, err)
	}
	return smp
}
