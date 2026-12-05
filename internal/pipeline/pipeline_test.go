package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"riskguard/internal/store"
)

func TestRun_EndToEndWithAdversary(t *testing.T) {
	dir := t.TempDir()
	runner := NewRunner(store.New())
	report, err := runner.Run(Config{
		Seed: 99, VariantsPerGroup: 4,
		IncludeAdversary: true, SnapshotDir: dir,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Versions) != 2 {
		t.Fatalf("want both policy versions, got %d", len(report.Versions))
	}

	for _, run := range report.Versions {
		if run.Evaluation.TotalRecords != report.RequestCount {
			t.Fatalf("version %s lost records: %d vs %d",
				run.Version, run.Evaluation.TotalRecords, report.RequestCount)
		}
		for _, guardrail := range run.Evaluation.Guardrails {
			if !guardrail.Passed {
				t.Fatalf("version %s guardrail %s failed: %s",
					run.Version, guardrail.Name, guardrail.Detail)
			}
		}
		if len(run.Evaluation.InconsistentGroups) == 0 {
			t.Fatalf("version %s should detect the adversarial groups", run.Version)
		}
		if _, err := os.Stat(run.SnapshotPath); err != nil {
			t.Fatalf("snapshot missing: %v", err)
		}
		var decoded map[string]any
		payload, err := os.ReadFile(run.SnapshotPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatalf("snapshot not valid JSON: %v", err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("want one snapshot per version, got %d", len(entries))
	}
}

func TestRun_WithoutAdversaryIsFullyStable(t *testing.T) {
	runner := NewRunner(store.New())
	report, err := runner.Run(Config{
		Seed: 7, VariantsPerGroup: 4,
		IncludeAdversary: false, SnapshotDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, run := range report.Versions {
		if len(run.Evaluation.InconsistentGroups) != 0 {
			t.Fatalf("clean corpus must be stable, got: %+v",
				run.Evaluation.InconsistentGroups)
		}
	}
}

func TestRun_AppendsBatchesToStore(t *testing.T) {
	archive := store.New()
	runner := NewRunner(archive)
	if _, err := runner.Run(Config{
		Seed: 1, VariantsPerGroup: 2, SnapshotDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	batches := archive.List()
	if len(batches) != 2 {
		t.Fatalf("want 2 retained batches (one per version), got %d", len(batches))
	}
	for _, batch := range batches {
		if filepath.Ext(batch.ID) != "" {
			t.Fatalf("batch id should not look like a file: %s", batch.ID)
		}
		if len(batch.Records) == 0 {
			t.Fatalf("batch %s retained no records", batch.ID)
		}
	}
}
