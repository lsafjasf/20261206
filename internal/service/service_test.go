package service_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/service"
)

func newService(t *testing.T) *service.Service {
	t.Helper()
	counter := 0
	svc, err := service.New(service.Options{
		DataDir: t.TempDir(),
		Clock: func() time.Time {
			return time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
		},
		ID: func(prefix string) string {
			counter++
			return fmt.Sprintf("%s-%04d", prefix, counter)
		},
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc
}

func TestReadySnapshotQuerySelectionAndArchive(t *testing.T) {
	svc := newService(t)
	record, err := svc.CreateSnapshot("amb-scope-phone")
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	if record.Status != domain.SnapshotReady || !record.Validation.Validated {
		t.Fatalf("unexpected snapshot: %+v", record)
	}
	if len(record.Rewrites) != 2 {
		t.Fatalf("scope prompt should have 2 rewrites, got %d", len(record.Rewrites))
	}
	for _, rw := range record.Rewrites {
		if rw.SnapshotID != record.Snapshot.ID || rw.SnapshotDigest != record.Snapshot.Digest {
			t.Fatalf("rewrite %s does not share snapshot", rw.ID)
		}
		if len(rw.Constraints) == 0 {
			t.Fatalf("rewrite %s has no explicit constraints", rw.ID)
		}
	}

	group, err := svc.Query(record.Snapshot.ID, service.QueryRequest{})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if group.MergeMode != "per_source" || len(group.Sources) != 3 {
		t.Fatalf("unexpected query group: %+v", group)
	}
	for _, source := range group.Sources {
		if source.SnapshotDigest != record.Snapshot.Digest {
			t.Fatalf("source %s lost shared snapshot", source.SourceID)
		}
		for _, item := range source.Results {
			if item.SourceID != source.SourceID {
				t.Fatalf("item %s lost source", item.ID)
			}
		}
	}
	updated, err := svc.Snapshot(record.Snapshot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != domain.SnapshotCompleted {
		t.Fatalf("snapshot status after query = %s", updated.Status)
	}

	selection, doc, err := svc.Select(record.Snapshot.ID, service.SelectionRequest{
		RewriteID: "rw-02-scope_widen",
		Operator:  "demo-reviewer",
		Rationale: "scope widened while constraints and negations stayed explicit",
	})
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if !selection.Validated || selection.ChosenLabel != "范围放宽（保留否定与预算约束）" {
		t.Fatalf("unexpected selection: %+v", selection)
	}
	if len(doc.Selections) != 1 || len(doc.RewriteRecords) != 1 {
		t.Fatalf("unexpected archive: selections=%d records=%d", len(doc.Selections), len(doc.RewriteRecords))
	}
	verification, err := svc.VerifyArchive()
	if err != nil {
		t.Fatal(err)
	}
	if !verification.Valid || verification.Selections != 1 {
		t.Fatalf("archive verification failed: %+v", verification)
	}
}

func TestNegationLossStopsBeforeRecallAndArchivesReason(t *testing.T) {
	svc := newService(t)
	record, err := svc.CreateSnapshot("amb-neg-nuts")
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	if record.Status != domain.SnapshotStopped {
		t.Fatalf("status = %s, want stopped", record.Status)
	}
	var found bool
	for _, rw := range record.Rewrites {
		if rw.Strategy == "negation_relax" {
			found = true
			if rw.Status != domain.StatusInvalid || rw.Invalidation == nil {
				t.Fatalf("negation relax candidate not invalidated: %+v", rw)
			}
			if rw.Invalidation.Code != domain.CodeNegationLost || rw.Invalidation.Reason == "" {
				t.Fatalf("bad invalidation: %+v", rw.Invalidation)
			}
		}
	}
	if !found {
		t.Fatal("negation relax candidate missing")
	}
	_, err = svc.Query(record.Snapshot.ID, service.QueryRequest{})
	var stopped *service.StoppedError
	if !errors.As(err, &stopped) {
		t.Fatalf("query error = %v, want StoppedError", err)
	}
	if len(stopped.Invalidations) == 0 {
		t.Fatalf("stopped error carries no invalidation reason")
	}
	if _, err := svc.Recall(record.Snapshot.ID); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("stopped snapshot unexpectedly produced recall: %v", err)
	}
	_, _, err = svc.Select(record.Snapshot.ID, service.SelectionRequest{
		RewriteID: "rw-01-synonym_expand", Operator: "reviewer", Rationale: "looks fine",
	})
	if !errors.As(err, &stopped) {
		t.Fatalf("select on stopped snapshot error = %v", err)
	}
	doc, err := svc.Archive()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Invalidations) != 1 {
		t.Fatalf("archive invalidations = %d", len(doc.Invalidations))
	}
	if doc.Invalidations[0].Code != domain.CodeNegationLost || doc.Invalidations[0].Reason == "" {
		t.Fatalf("archive lost invalidation reason: %+v", doc.Invalidations[0])
	}
	if len(doc.Selections) != 0 {
		t.Fatalf("stopped snapshot archived a manual selection")
	}
}

func TestSourceSubsetStillIncludesOriginal(t *testing.T) {
	svc := newService(t)
	record, err := svc.CreateSnapshot("amb-scope-phone")
	if err != nil {
		t.Fatal(err)
	}
	group, err := svc.Query(record.Snapshot.ID, service.QueryRequest{Sources: []string{"rw-02-scope_widen"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(group.Sources) != 2 || group.Sources[0].SourceID != domain.SourceOriginal {
		t.Fatalf("subset query did not keep original side by side: %+v", group.Sources)
	}
}

func TestUnknownMockQuestion(t *testing.T) {
	svc := newService(t)
	_, err := svc.CreateSnapshot("missing")
	if !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
	if _, err := svc.CreateSnapshot(""); !errors.Is(err, service.ErrInvalidRequest) {
		t.Fatalf("empty mock error = %v", err)
	}
}

func TestArchiveFileExistsWithValidatedCrossReferences(t *testing.T) {
	svc := newService(t)
	if _, err := svc.CreateSnapshot("amb-neg-laptop"); err != nil {
		t.Fatal(err)
	}
	verification, err := svc.VerifyArchive()
	if err != nil {
		t.Fatal(err)
	}
	if !verification.Valid {
		t.Fatalf("archive invalid: %+v", verification)
	}
	if verification.Invalidations != 1 {
		t.Fatalf("invalidations = %d", verification.Invalidations)
	}
}
