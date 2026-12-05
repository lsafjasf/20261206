package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"reviewd/internal/model"
	"reviewd/internal/store"
)

func TestAdjudicationsPersistToBatchFile(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := st.SaveAdjudication(model.Adjudication{ConflictID: "c1", FinalLevel: model.LevelHigh})
	if err != nil {
		t.Fatal(err)
	}
	if batch != 1 {
		t.Fatalf("want batch 1, got %d", batch)
	}
	if _, err := os.Stat(filepath.Join(dir, "adjudications", "batch-0001.json")); err != nil {
		t.Fatalf("batch file missing: %v", err)
	}
	all, err := st.Adjudications()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].ConflictID != "c1" {
		t.Fatalf("round-trip failed: %+v", all)
	}
}

func TestThresholdsPersistToBatchFile(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveThreshold(model.ThresholdRecord{RuleID: "r1", OldThreshold: 0.2, NewThreshold: 0.5}); err != nil {
		t.Fatal(err)
	}
	records, err := st.Thresholds()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].OldThreshold != 0.2 {
		t.Fatalf("threshold archive failed: %+v", records)
	}
}
