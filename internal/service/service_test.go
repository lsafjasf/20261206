package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"datasentinel/internal/auth"
	"datasentinel/internal/domain"
)

func testClock() func() time.Time {
	base := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	return func() time.Time {
		base = base.Add(time.Second)
		return base
	}
}

func seededService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	svc := New(dir, testClock())
	svc.Store.AddBenchmark(&domain.Benchmark{
		ID: "bench-1", Name: "Bench", SampleIDs: []string{"online-1"},
		NotifyEmails: []string{"owner@example.test"},
	})

	must(t, func() error {
		_, _, e := svc.Ingest(IngestRequest{
			ID:      "train-1",
			Content: "the quick brown fox jumps over the lazy dog while the morning sun rises",
			Origin:  domain.OriginTraining, SourceRef: "t#1", Language: "en",
		})
		return e
	}())
	must(t, func() error {
		_, _, e := svc.Ingest(IngestRequest{
			ID:      "online-1",
			Content: "the rapid chestnut vixen leaps across the sluggish hound while the morning sun rises",
			Origin:  domain.OriginOnline, SourceRef: "o#1", Language: "en",
			BenchmarkID: "bench-1",
		})
		return e
	}())
	return svc
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestWithdrawNotifiesBenchmarkAndIsolatesWholeCluster(t *testing.T) {
	svc := seededService(t)

	var clusterID string
	for _, c := range svc.Store.ListClusters() {
		if c.Contaminated {
			clusterID = c.ID
		}
	}
	if clusterID == "" {
		t.Fatal("expected a contaminated cluster")
	}

	result, err := svc.WithdrawCluster(clusterID, "operator", "leak confirmed")
	must(t, err)

	for _, s := range result.Withdrawn {
		if s.Status != domain.StatusWithdrawn {
			t.Fatalf("sample %s not withdrawn", s.ID)
		}
		if s.Version < 3 {
			t.Fatalf("expected quarantine+withdraw revisions, version = %d", s.Version)
		}
	}
	if len(result.Notifications) != 1 || result.Notifications[0].BenchmarkID != "bench-1" {
		t.Fatalf("expected one benchmark notification, got %+v", result.Notifications)
	}
	benchmarks := svc.Store.ListBenchmarks()
	if !benchmarks[0].Affected {
		t.Fatal("referenced benchmark must be flagged affected")
	}
}

func TestReplacingOneCopyKeepsContamination(t *testing.T) {
	svc := seededService(t)

	before, found := svc.Store.ClusterForSample("online-1")
	if !found || !before.Contaminated {
		t.Fatal("test setup should contain a contaminated cluster")
	}

	sample, affected, err := svc.ReplaceOneCopy("online-1",
		"the quick brown fox jumps over the lazy dog while the bright evening sun sets", "operator")
	must(t, err)
	if sample.Version != 2 {
		t.Fatalf("replacement should bump version to 2, got %d", sample.Version)
	}

	// A partial rewrite stays inside the same cluster; replacing one copy
	// bumps its version but the cluster remains contaminated.
	if affected == nil || !affected.Contaminated {
		t.Fatal("partially rewritten copy must remain in the contaminated cluster")
	}
	contaminated := 0
	for _, c := range svc.Store.ListClusters() {
		if c.Contaminated {
			contaminated++
		}
	}
	if contaminated == 0 {
		t.Fatal("single-copy replacement must not silently erase contamination tracking")
	}
}

func TestRoleBasedExport(t *testing.T) {
	svc := seededService(t)

	viewerPath, viewerPayload, err := svc.Export(auth.RoleViewer)
	must(t, err)
	if _, err := os.Stat(viewerPath); err != nil {
		t.Fatalf("export file missing: %v", err)
	}
	if viewerPayload.Manifest.IncludesLeakPaths || viewerPayload.Manifest.IncludesEvidence {
		t.Fatal("viewer must not receive leak paths or evidence trees")
	}
	if len(viewerPayload.Audit) != 0 || len(viewerPayload.Notifications) != 0 {
		t.Fatal("viewer must not receive audit trails or benchmark notifications")
	}
	for _, s := range viewerPayload.Samples {
		if s.Content != "" && s.Content[0] != '[' {
			t.Fatalf("viewer sample content must be redacted, got %q", s.Content)
		}
	}

	auditorPath, auditorPayload, err := svc.Export(auth.RoleAuditor)
	must(t, err)
	if !auditorPayload.Manifest.IncludesLeakPaths || len(auditorPayload.ModelVersions) == 0 {
		t.Fatal("auditor export must include leak paths and retained model versions")
	}
	if len(auditorPayload.Audit) == 0 {
		t.Fatal("auditor export must include the audit trail")
	}
	if filepath.Dir(viewerPath) != filepath.Dir(auditorPath) {
		t.Fatal("all exports should share the role-scoped export directory")
	}
}
