package migrate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testMockPath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"../../mock/vectors.json", "mock/vectors.json"} {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	t.Skip("mock/vectors.json fixture not found")
	return ""
}

func newTestOrch(t *testing.T, virtual bool) (*Orchestrator, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{
		MockPath:      testMockPath(t),
		DataDir:       dir,
		Seed:          40052,
		BatchSize:     2,
		WindowSeconds: 1800,
	}
	if virtual {
		cfg.Clock = NewVirtualClock(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	}
	orch, err := New(cfg)
	if err != nil {
		t.Fatalf("New orchestrator: %v", err)
	}
	return orch, dir
}

func TestRunLifecycleProducesAllArtifactsAndChecks(t *testing.T) {
	orch, dir := newTestOrch(t, true)
	report, err := orch.RunLifecycle(LifecycleConfig{Seed: 40052, Repetitions: 8})
	if err != nil {
		t.Fatalf("RunLifecycle: %v", err)
	}
	if !report.OK {
		for _, ch := range report.Checks {
			if !ch.OK {
				t.Errorf("check failed: %s — %s", ch.Name, ch.Detail)
			}
		}
		t.Fatal("lifecycle report not OK")
	}
	if report.FinalActiveVersion != "v1" || report.FinalPhase != PhaseRolledBack {
		t.Fatalf("unexpected final state: %s %s", report.FinalPhase, report.FinalActiveVersion)
	}
	for _, name := range []string{
		ArtifactComparison, ArtifactPlan, ArtifactBatches, ArtifactShardStates,
		ArtifactRollbackPoints, ArtifactQueryResults, ArtifactLatency, ArtifactReport,
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("artifact missing: %s: %v", name, err)
		}
	}
}

func TestLifecycleIsReproducible(t *testing.T) {
	run := func() []byte {
		orch, dir := newTestOrch(t, true)
		report, err := orch.RunLifecycle(LifecycleConfig{Seed: 777, Repetitions: 4})
		if err != nil || !report.OK {
			t.Fatalf("lifecycle failed: ok=%v err=%v", report != nil && report.OK, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, ArtifactBatches))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := run()
	second := run()
	if string(first) != string(second) {
		t.Fatal("migration-batches.json must be byte-stable for the same seed and virtual clock")
	}
}
