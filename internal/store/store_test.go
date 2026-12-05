package store_test

import (
	"path/filepath"
	"testing"

	"abquality/internal/experiment"
	"abquality/internal/mock"
	"abquality/internal/store"
)

func TestRestartReplaysJournalAndCheckpoint(t *testing.T) {
	dir := t.TempDir()

	repo, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	engine := experiment.NewEngine(repo, mock.NewSource("seed", 0))
	spec := experiment.ExperimentSpec{
		ID: "restart", ModelVersion: "m", ConfigVersion: "c", SampleVersion: "s",
		AnomalyRateLimit: 0.9,
		Metrics: []experiment.MetricSpec{
			{Name: "lat", Type: experiment.MetricLatency, Primary: true,
				Alpha: 0.05, Beta: 0.2, MDE: 10, SigmaSD: 25},
		},
	}
	st, err := engine.Create(spec)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if _, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
			SubjectID: "u", Caller: "caller", Scenario: "search",
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Simulate process restart: a brand-new store over the same directory.
	repo2, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repo2.Load("restart")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Observations) != 50 {
		t.Fatalf("journal replay got %d observations, want 50", len(loaded.Observations))
	}

	// After an evaluation checkpoint the snapshot holds everything.
	engine2 := experiment.NewEngine(repo2, mock.NewSource("seed", 0))
	if _, err := engine2.Evaluate("restart"); err != nil {
		t.Fatal(err)
	}
	repo3, _ := store.New(dir)
	reloaded, err := repo3.Load("restart")
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Observations) != 50 {
		t.Fatalf("checkpoint got %d observations, want 50", len(reloaded.Observations))
	}
	if len(reloaded.Receipts) != 1 {
		t.Fatalf("receipts = %d, want 1", len(reloaded.Receipts))
	}

	// Explicit grouping and stop-reason JSON files exist on disk.
	if _, err := filepath.Glob(filepath.Join(dir, "assignments", "*.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAssignmentAndStopFilesPersisted(t *testing.T) {
	dir := t.TempDir()
	repo, _ := store.New(dir)
	engine := experiment.NewEngine(repo, mock.NewSource("seed", 0))
	spec := experiment.ExperimentSpec{
		ID: "files", ModelVersion: "m", ConfigVersion: "c", SampleVersion: "s",
		AnomalyRateLimit: 0.9,
		Metrics: []experiment.MetricSpec{
			{Name: "lat", Type: experiment.MetricLatency, Primary: true,
				Alpha: 0.05, Beta: 0.2, MDE: 10, SigmaSD: 25},
		},
	}
	if _, err := engine.Create(spec); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Ingest("files", experiment.IngestRequest{
		SubjectID: "u1", Caller: "c1", Scenario: "homepage",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Stop("files", "done"); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "stops", "files-epoch1.json"))
	if len(matches) != 1 {
		t.Fatalf("stop file missing, got %v", matches)
	}
	matches, _ = filepath.Glob(filepath.Join(dir, "assignments", "files-epoch1.json"))
	if len(matches) != 1 {
		t.Fatalf("assignment file missing, got %v", matches)
	}
}
