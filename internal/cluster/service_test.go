package cluster

import (
	"errors"
	"testing"
	"time"

	"dedupcluster/internal/model"
	"dedupcluster/internal/store"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }
func (c *testClock) advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func newTestService(t *testing.T) (*Service, *testClock) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	clk := &testClock{t: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)}
	svc, err := New(st, WithClock(clk.now))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc, clk
}

func mustIngest(t *testing.T, svc *Service, req IngestRequest) *IngestResult {
	t.Helper()
	res, err := svc.Ingest(req)
	if err != nil {
		t.Fatalf("Ingest(%s): %v", req.ID, err)
	}
	return res
}

func src(kind model.SourceKind, ref, parent string) model.Source {
	return model.Source{Kind: kind, Ref: ref, ParentID: parent}
}

func TestExactDuplicatesShareClusterWithReasonAndMapping(t *testing.T) {
	svc, _ := newTestService(t)
	r1 := mustIngest(t, svc, IngestRequest{
		ID: "a1", Text: "列出当前运行的服务", Lang: "zh", Perms: []string{"service:read"},
		Source: src(model.SourceDataset, "ops-corpus", ""), AutoDecide: true, Actor: "seed",
	})
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "a2", Text: "列出当前运行的服务", Lang: "zh", Perms: []string{"service:read"},
		Source: src(model.SourceImport, "ops-export", ""), AutoDecide: true, Actor: "import",
	})
	if r1.ClusterID != r2.ClusterID {
		t.Fatalf("exact duplicates landed in %s and %s", r1.ClusterID, r2.ClusterID)
	}
	c, err := svc.GetCluster(r1.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 2 {
		t.Fatalf("cluster version = %d, want 2 (create + member_added)", c.Version)
	}
	if len(c.Members) != 2 {
		t.Fatalf("members = %d, want 2", len(c.Members))
	}
	m2 := svc.Mapping()
	byID := map[string]model.MappingEntry{}
	for _, m := range m2 {
		byID[m.SampleID] = m
	}
	if byID["a1"].Disposition != model.DispRetained || byID["a1"].Role != model.RoleRepresentative {
		t.Fatalf("a1 mapping wrong: %+v", byID["a1"])
	}
	if byID["a2"].Disposition != model.DispExcluded || byID["a2"].Reason != model.ReasonExactText {
		t.Fatalf("a2 mapping wrong: %+v", byID["a2"])
	}
	eval := svc.EvalSet()
	if len(eval) != 1 || eval[0].Sample.ID != "a1" {
		t.Fatalf("eval set = %+v, want only a1", eval)
	}
}

func TestNearParaphraseSameVariantIsExcludedWithReason(t *testing.T) {
	svc, _ := newTestService(t)
	mustIngest(t, svc, IngestRequest{
		ID: "p1", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceDataset, "zh-eval", ""), AutoDecide: true,
	})
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "p2", Text: "怎么重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	})
	if r2.Disposition != model.DispExcluded || r2.Reason != model.ReasonNearSemantic {
		t.Fatalf("paraphrase outcome = %s/%s reason=%s", r2.Role, r2.Disposition, r2.Reason)
	}
	c, _ := svc.GetCluster(r2.ClusterID)
	var foundSignal bool
	for _, m := range c.Members {
		if m.SampleID == "p2" {
			for _, sig := range m.LinkedBy {
				if sig == "semantic_fingerprint" {
					foundSignal = true
				}
			}
		}
	}
	if !foundSignal {
		t.Fatalf("p2 missing semantic_fingerprint link: %+v", c.Members)
	}
	st := svc.Stats()
	if st.ExcludedTotal != 1 || st.RetainedTotal != 1 {
		t.Fatalf("stats excluded=%d retained=%d", st.ExcludedTotal, st.RetainedTotal)
	}
}

func TestLanguageDifferenceIsPreservedAsVariant(t *testing.T) {
	svc, _ := newTestService(t)
	r1 := mustIngest(t, svc, IngestRequest{
		ID: "l1", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceDataset, "zh-support", ""), AutoDecide: true,
	})
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "l2", Text: "How do I reset my account password?", Lang: "en", Perms: []string{"account:read"},
		Source: src(model.SourceMock, "local-rewrite-mock/v1", "l1"), AutoDecide: true,
	})
	if r1.ClusterID != r2.ClusterID {
		t.Fatalf("source-linked translation must join parent cluster: %s vs %s", r1.ClusterID, r2.ClusterID)
	}
	if r2.Disposition != model.DispRetainedVariant || r2.Role != model.RoleVariantRepresentative {
		t.Fatalf("cross-language rewrite must be retained as variant, got %s/%s", r2.Role, r2.Disposition)
	}
	c, _ := svc.GetCluster(r2.ClusterID)
	if len(c.Groups) != 2 {
		t.Fatalf("variant groups = %d, want 2: %+v", len(c.Groups), c.Groups)
	}
	var langDiff *model.DimensionDiff
	for i := range c.Differences {
		if c.Differences[i].Dimension == "language" {
			langDiff = &c.Differences[i]
		}
	}
	if langDiff == nil || langDiff.From != "zh" || langDiff.To != "en" {
		t.Fatalf("language difference not recorded: %+v", c.Differences)
	}
	for _, m := range c.Members {
		if m.Disposition == model.DispExcluded {
			t.Fatalf("language variant %s must not be excluded", m.SampleID)
		}
	}
	eval := svc.EvalSet()
	if len(eval) != 2 {
		t.Fatalf("eval set must keep both languages, got %d: %+v", len(eval), eval)
	}
	st := svc.Stats()
	if st.ByLang["zh"] != 1 || st.ByLang["en"] != 1 {
		t.Fatalf("retained language coverage wrong: %v", st.ByLang)
	}
}

func TestPermissionDifferenceIsPreservedAndCanSplit(t *testing.T) {
	svc, _ := newTestService(t)
	mustIngest(t, svc, IngestRequest{
		ID: "q1", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:read"},
		Source: src(model.SourceDataset, "zh-support", ""), AutoDecide: true,
	})
	r2 := mustIngest(t, svc, IngestRequest{
		ID: "q2", Text: "如何重置账户密码？", Lang: "zh", Perms: []string{"account:reset", "write"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	})
	if r2.Disposition != model.DispRetainedVariant {
		t.Fatalf("permission variant must be retained, got %s reason=%s", r2.Disposition, r2.Reason)
	}
	c, _ := svc.GetCluster(r2.ClusterID)
	var permDiff bool
	for _, d := range c.Differences {
		if d.Dimension == "permissions" {
			permDiff = true
		}
	}
	if !permDiff {
		t.Fatalf("permission difference missing: %+v", c.Differences)
	}
	res, err := svc.Decide(c.ID, DecisionRequest{Actor: "operator", Action: "split_variants"})
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(res.CreatedClusters) != 1 {
		t.Fatalf("created clusters = %d, want 1", len(res.CreatedClusters))
	}
	newID := res.CreatedClusters[0].ID
	if res.CreatedClusters[0].PrimaryKey != "zh|account:reset,write" || res.CreatedClusters[0].Version != 1 {
		t.Fatalf("split cluster wrong: %+v", res.CreatedClusters[0])
	}
	mapping := map[string]model.MappingEntry{}
	for _, m := range svc.Mapping() {
		mapping[m.SampleID] = m
	}
	if mapping["q2"].ClusterID != newID {
		t.Fatalf("q2 mapping cluster = %s, want %s", mapping["q2"].ClusterID, newID)
	}
	if mapping["q1"].ClusterID != c.ID {
		t.Fatalf("q1 mapping moved unexpectedly: %s", mapping["q1"].ClusterID)
	}
	eval := svc.EvalSet()
	if len(eval) != 2 {
		t.Fatalf("split must preserve both permission variants in eval set, got %d", len(eval))
	}
	if _, err := svc.Decide(c.ID, DecisionRequest{Actor: "op", Action: "split_variants"}); !errors.Is(err, ErrNoSplitTarget) {
		t.Fatalf("second split expected ErrNoSplitTarget, got %v", err)
	}
}

func TestIncrementalIngestUpdatesOnlyAffectedCluster(t *testing.T) {
	svc, clk := newTestService(t)
	ids := []string{"cA", "cB", "cC"}
	texts := map[string]struct {
		text  string
		perms []string
	}{
		"cA": {"列出当前运行的服务", []string{"service:read"}},
		"cB": {"解释一下 HTTP 状态码 429 的含义", []string{"docs:read"}},
		"cC": {"如何删除数据库中的所有记录？", []string{"data:delete", "write"}},
	}
	clusterOf := map[string]string{}
	for _, id := range ids {
		r := mustIngest(t, svc, IngestRequest{
			ID: id, Text: texts[id].text, Lang: "zh", Perms: texts[id].perms,
			Source: src(model.SourceDataset, "corpus", ""), AutoDecide: true,
		})
		clusterOf[id] = r.ClusterID
		clk.advance(time.Minute)
	}

	snapshot := map[string]model.Cluster{}
	for _, id := range ids {
		c, err := svc.GetCluster(clusterOf[id])
		if err != nil {
			t.Fatal(err)
		}
		snapshot[id] = *c
	}

	clk.advance(time.Minute)
	r := mustIngest(t, svc, IngestRequest{
		ID: "b-new", Text: "HTTP 429 状态码的含义是什么？", Lang: "zh", Perms: []string{"docs:read"},
		Source: src(model.SourceManual, "intake", ""), AutoDecide: true,
	})
	if len(r.AffectedClusterIDs) != 1 || r.AffectedClusterIDs[0] != clusterOf["cB"] {
		t.Fatalf("affected = %v, want only %s", r.AffectedClusterIDs, clusterOf["cB"])
	}
	for _, id := range ids {
		c, err := svc.GetCluster(clusterOf[id])
		if err != nil {
			t.Fatal(err)
		}
		old := snapshot[id]
		if id == "cB" {
			if c.Version != old.Version+1 {
				t.Fatalf("affected cluster version %d -> %d", old.Version, c.Version)
			}
			if len(c.Members) != 2 {
				t.Fatalf("cB members = %d, want 2", len(c.Members))
			}
			if r.Disposition != model.DispExcluded {
				t.Fatalf("near duplicate b-new should be excluded, got %s", r.Disposition)
			}
			continue
		}
		if c.Version != old.Version {
			t.Fatalf("unaffected cluster %s version changed %d -> %d", id, old.Version, c.Version)
		}
		if !c.UpdatedAt.Equal(old.UpdatedAt) || len(c.Events) != len(old.Events) || len(c.Members) != len(old.Members) {
			t.Fatalf("unaffected cluster %s mutated: updated %s->%s events %d->%d members %d->%d",
				id, old.UpdatedAt, c.UpdatedAt, len(old.Events), len(c.Events), len(old.Members), len(c.Members))
		}
	}
}
