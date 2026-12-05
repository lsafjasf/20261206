package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"covergrid/internal/coverage"
	"covergrid/internal/domain"
)

func TestPersistAndRestore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	st, err := New(dir)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	number := st.NextRunNumber()
	run := domain.Run{
		RunID:     "run-0001",
		StartedAt: time.Now().UTC(),
		Candidates: []domain.Candidate{
			{
				ID: "c1", RunID: "run-0001",
				Cell:             domain.CellKey{Language: domain.LangZH, Task: domain.TaskQA, Risk: domain.RiskLow},
				State:            domain.StateIncluded,
				ProcessingStatus: domain.ProcAccepted,
				Confidence:       0.9,
			},
		},
	}
	snap := coverage.NewAnalyzer(nil).Build(run)
	sources := coverage.BuildSourceReport(run)
	if err := st.SaveRun(run, snap, sources); err != nil {
		t.Fatalf("save run: %v", err)
	}
	plan := coverage.BuildPlan(snap, "run-0002")
	if err := st.SavePlan(plan); err != nil {
		t.Fatalf("save plan: %v", err)
	}
	if err := st.AppendDelivery(domain.DeliveryRecord{
		Kind: domain.ArtifactSnapshot, RunID: "run-0001",
		Status: domain.DeliveryDelivered, Path: "/tmp/x.json",
	}); err != nil {
		t.Fatalf("append delivery: %v", err)
	}

	reopened, err := New(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if got := reopened.NextRunNumber(); got != number+1 {
		t.Fatalf("counter restored = %d, want %d", got, number+1)
	}
	gotRun, err := reopened.GetRun("run-0001")
	if err != nil || len(gotRun.Candidates) != 1 {
		t.Fatalf("run restore: %v %+v", err, gotRun)
	}
	gotSnap, err := reopened.GetSnapshot("run-0001")
	if err != nil || gotSnap.SchemaVersion != domain.SchemaVersion || len(gotSnap.Cells) != 64 {
		t.Fatalf("snapshot restore failed: %v", err)
	}
	gotPlan, err := reopened.GetPlan("run-0001")
	if err != nil || gotPlan.NextRunID != "run-0002" {
		t.Fatalf("plan restore failed: %v", err)
	}
	if gotSources, err := reopened.GetSourceReport("run-0001"); err != nil || len(gotSources.Sources) != 1 {
		t.Fatalf("source report restore failed: %v", err)
	}
	if len(reopened.Deliveries()) != 1 {
		t.Fatalf("deliveries not restored")
	}
	if _, err := reopened.GetRun("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
