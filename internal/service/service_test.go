package service

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"covergrid/internal/coverage"
	"covergrid/internal/delivery"
	"covergrid/internal/domain"
	"covergrid/internal/store"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	deliverer, err := delivery.New(filepath.Join(dir, "artifacts"))
	if err != nil {
		t.Fatalf("deliverer: %v", err)
	}
	t.Cleanup(func() { _ = deliverer.Close() })
	baseTime := time.Date(2026, 1, 6, 8, 0, 0, 0, time.UTC)
	return New(st, deliverer, baseTime)
}

func TestServiceChronicGapAcrossRuns(t *testing.T) {
	svc := newTestService(t)
	emptyKey := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskCritical}

	var chronicSeen bool
	for range 3 {
		snap, run, err := svc.IngestRun()
		if err != nil {
			t.Fatalf("ingest: %v", err)
		}
		for _, m := range snap.Cells {
			if m.Cell == emptyKey {
				if m.EffectiveCount != 0 {
					t.Fatalf("%s must stay empty in %s", emptyKey, run.RunID)
				}
				if m.Gap == domain.GapChronic {
					chronicSeen = true
				}
			}
		}
	}
	if !chronicSeen {
		t.Fatalf("chronic gap never escalated across three runs")
	}

	// 总量持续增长，但缺口单元格仍然存在。
	third, err := svc.GetSnapshot("run-0003")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if third.Totals.GapCells == 0 {
		t.Fatalf("growing totals masked local gaps")
	}
}

func TestServiceDeliverAllArtifactKinds(t *testing.T) {
	svc := newTestService(t)
	if _, _, err := svc.IngestRun(); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	for _, kind := range []domain.ArtifactKind{
		domain.ArtifactSnapshot, domain.ArtifactSources, domain.ArtifactPlan,
	} {
		rec, err := svc.DeliverArtifact(delivery.RoleOwner, "run-0001", kind)
		if err != nil || rec.Status != domain.DeliveryDelivered {
			t.Fatalf("deliver %s: rec=%+v err=%v", kind, rec, err)
		}
	}

	// plan 此前未显式构建，投递链路应自动补建且可回读。
	plan, err := svc.GetPlan("run-0001")
	if err != nil || plan.SchemaVersion != domain.SchemaVersion {
		t.Fatalf("auto-built plan missing: %v", err)
	}

	_, err = svc.DeliverArtifact(delivery.RoleReader, "run-0001", domain.ArtifactSnapshot)
	if !errors.Is(err, delivery.ErrPermissionDenied) {
		t.Fatalf("reader must be denied, got %v", err)
	}
	if len(svc.Deliveries()) != 4 {
		t.Fatalf("all delivery attempts including denial must be recorded")
	}
}

func TestServiceCompareRejectsLegacy(t *testing.T) {
	svc := newTestService(t)
	svc.IngestRun()
	svc.IngestRun()

	old, _ := svc.GetSnapshot("run-0001")
	old.SchemaVersion = "covergrid/v1"
	if _, err := svc.Compare("run-0001", "run-0002"); !errors.Is(err, coverage.ErrIncompatibleVersions) {
		t.Fatalf("legacy compare must fail, got %v", err)
	}
}
