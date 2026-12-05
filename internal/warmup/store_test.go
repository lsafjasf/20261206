package warmup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExecuteInvalidatesOldModelVersionAndPersistsJSON(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	firstPlan, firstBatch, err := store.Execute(sampleSnapshot(), "v1", 10, "run-v1")
	if err != nil {
		t.Fatal(err)
	}
	if firstPlan.SelectedCount != len(sampleSnapshot().Records) {
		t.Fatalf("v1 selected = %d", firstPlan.SelectedCount)
	}
	if len(firstBatch.Selected) != len(sampleSnapshot().Records) {
		t.Fatalf("v1 batch selected = %d", len(firstBatch.Selected))
	}

	secondPlan, secondBatch, err := store.Execute(sampleSnapshot(), "v2", 5, "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPlan.StaleCacheEntries) != len(sampleSnapshot().Records) {
		t.Fatalf("stale entries = %d", len(secondPlan.StaleCacheEntries))
	}
	if secondBatch.ModelVersion != "v2" {
		t.Fatalf("batch model version = %q", secondBatch.ModelVersion)
	}

	var batches []ExecutionBatch
	decodeFile(t, store.File(batchesFile), &batches)
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	var evictions []EvictionBatch
	decodeFile(t, store.File(evictionsFile), &evictions)
	if len(evictions) != 1 {
		t.Fatalf("evictions = %d, want 1", len(evictions))
	}
	if evictions[0].PreviousVersion != "v1" || evictions[0].NewModelVersion != "v2" {
		t.Fatalf("eviction versions = %q -> %q", evictions[0].PreviousVersion, evictions[0].NewModelVersion)
	}
	if len(evictions[0].Evicted) != len(sampleSnapshot().Records) {
		t.Fatalf("evicted entries = %d", len(evictions[0].Evicted))
	}

	state, err := store.State()
	if err != nil {
		t.Fatal(err)
	}
	if state.ModelVersion != "v2" {
		t.Fatalf("cache state version = %q", state.ModelVersion)
	}
	for _, entry := range state.Entries {
		if entry.ModelVersion != "v2" {
			t.Fatalf("retained stale entry %+v", entry)
		}
	}
}

func TestManualAndAutomaticAuditStaySeparateAndReconcile(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Execute(sampleSnapshot(), "v1", 1.2, "run-audit"); err != nil {
		t.Fatal(err)
	}

	var automatic []AutomaticResult
	decodeFile(t, store.File(automaticFile), &automatic)
	if len(automatic) != 1 || automatic[0].RunID != "run-audit" {
		t.Fatalf("automatic results = %+v", automatic)
	}
	if _, err := os.Stat(store.File(manualFile)); !os.IsNotExist(err) {
		t.Fatalf("manual audit file should not exist before operator input: %v", err)
	}

	decision, err := store.RecordManual(
		"run-audit",
		"v1",
		0.8,
		[]string{"hot", "medium"},
		"operator override",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(decision.Selected) != 2 {
		t.Fatalf("manual selected = %d", len(decision.Selected))
	}

	var manual []ManualDecision
	decodeFile(t, store.File(manualFile), &manual)
	if len(manual) != 1 || manual[0].RunID != "run-audit" {
		t.Fatalf("manual decisions = %+v", manual)
	}
	var rawAutomatic []map[string]any
	decodeFile(t, store.File(automaticFile), &rawAutomatic)
	if _, containsManual := rawAutomatic[0]["note"]; containsManual {
		t.Fatal("manual fields leaked into the automatic result file")
	}

	reconciled, err := store.Reconcile("run-audit")
	if err != nil {
		t.Fatal(err)
	}
	if reconciled.RunID != "run-audit" {
		t.Fatalf("reconciliation run ID = %q", reconciled.RunID)
	}
	if reconciled.Status != "budget_mismatch" && reconciled.Status != "selection_mismatch" {
		t.Fatalf("unexpected reconciliation status = %q", reconciled.Status)
	}
	if reconciled.Matched {
		t.Fatal("manual and automatic decisions should differ")
	}
	if reconciled.DifferenceCount == 0 {
		t.Fatal("expected a non-zero difference")
	}
	if reconciled.BudgetDelta != -0.4 {
		t.Fatalf("budget delta = %v, want -0.4", reconciled.BudgetDelta)
	}
}

func TestReconcileMissingAutomaticResult(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordManual("run-manual-only", "v1", 1, []string{"hot"}, ""); err != nil {
		t.Fatal(err)
	}
	result, err := store.Reconcile("run-manual-only")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "missing_automatic" || result.Matched {
		t.Fatalf("reconciliation = %+v", result)
	}
}

func decodeFile(t *testing.T, path string, target any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func TestStoreCreatesDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if store.File(batchesFile) != filepath.Join(dir, batchesFile) {
		t.Fatalf("artifact path = %q", store.File(batchesFile))
	}
}
