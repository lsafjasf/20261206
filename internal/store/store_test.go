package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lsafjasf/20261206/internal/mock"
	"github.com/lsafjasf/20261206/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := New(dir, mock.NewDocument(), mock.NewVersions(), mock.NewAnnotations())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return st
}

func TestSaveBatchPersistsJSONAndMovesAnnotations(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir, mock.NewDocument(), mock.NewVersions(), mock.NewAnnotations())
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	batch := model.Batch{
		ID:          "batch-test-01",
		DocumentID:  "doc-1",
		FromVersion: "doc-1-v1",
		ToVersion:   "doc-1-v2",
		Handler:     "carol",
		CreatedAt:   now,
		Items: []model.RelocationItem{{
			AnnotationID: "ann-1",
			Status:       model.StatusRelocated,
			From:         mock.NewAnnotations()[0].Origin,
			To: &model.Location{
				VersionID:       "doc-1-v2",
				Page:            1,
				ParagraphID:     "v2-p3",
				ParagraphNumber: "3",
			},
			OriginalText: "请明确里程碑的具体日期与验收人。",
		}},
		RelocatedIDs: []string{"ann-1"},
	}
	if _, err := st.SaveBatch(batch); err != nil {
		t.Fatalf("save batch: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "batch-test-01.json"))
	if err != nil {
		t.Fatalf("batch file not written: %v", err)
	}
	var onDisk model.Batch
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("batch file is not valid JSON: %v", err)
	}
	if onDisk.Handler != "carol" || len(onDisk.Items) != 1 {
		t.Fatalf("persisted batch mismatch: %+v", onDisk)
	}

	ann, _ := st.GetAnnotation("ann-1")
	if ann.Current.ParagraphID != "v2-p3" || ann.Status != model.StatusRelocated {
		t.Fatalf("annotation not moved: %+v", ann.Current)
	}
	if len(ann.History) != 2 || ann.History[1].BatchID != "batch-test-01" {
		t.Fatalf("history entry missing: %+v", ann.History)
	}

	// Reopening the store reloads the batch index from disk.
	reopened, err := New(dir, mock.NewDocument(), mock.NewVersions(), mock.NewAnnotations())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.GetBatch("batch-test-01"); !ok {
		t.Fatal("reloaded store did not pick up batch JSON")
	}
}

func TestPendingAnnotationKeepsOriginalLocation(t *testing.T) {
	st := newTestStore(t)
	origin, _ := st.GetAnnotation("ann-8")
	batch := model.Batch{
		ID:         "batch-pending-01",
		DocumentID: "doc-1",
		CreatedAt:  time.Now().UTC(),
		Items: []model.RelocationItem{{
			AnnotationID: "ann-8",
			Status:       model.StatusPending,
			From:         origin.Origin,
			OriginalText: origin.Content,
			ConflictNote: "段落已删除",
		}},
		PendingIDs: []string{"ann-8"},
	}
	if _, err := st.SaveBatch(batch); err != nil {
		t.Fatal(err)
	}
	ann, _ := st.GetAnnotation("ann-8")
	if ann.Status != model.StatusPending {
		t.Fatalf("want pending, got %s", ann.Status)
	}
	if ann.Current != ann.Origin {
		t.Fatalf("pending annotation must keep original location, got %+v", ann.Current)
	}
}

func TestConfirmResolvesPendingAnnotation(t *testing.T) {
	st := newTestStore(t)
	origin, _ := st.GetAnnotation("ann-2")
	if _, err := st.SaveBatch(model.Batch{
		ID:         "batch-confirm-setup",
		DocumentID: "doc-1",
		CreatedAt:  time.Now().UTC(),
		Items: []model.RelocationItem{{
			AnnotationID: "ann-2",
			Status:       model.StatusPending,
			From:         origin.Origin,
			OriginalText: origin.Content,
		}},
		PendingIDs: []string{"ann-2"},
	}); err != nil {
		t.Fatal(err)
	}

	updated, err := st.Confirm(model.Confirmation{
		AnnotationID: "ann-2",
		VersionID:    "doc-1-v2",
		ParagraphID:  "v2-p6",
		Handler:      "carol",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.StatusRelocated || updated.Current.ParagraphID != "v2-p6" {
		t.Fatalf("confirmation did not move annotation: %+v", updated)
	}
	last := updated.History[len(updated.History)-1]
	if last.BatchID != "" || last.Note == "" {
		t.Fatalf("confirmation history entry wrong: %+v", last)
	}

	if _, err := st.Confirm(model.Confirmation{
		AnnotationID: "ann-2",
		VersionID:    "doc-1-v2",
		ParagraphID:  "v2-p6",
	}); err == nil {
		t.Fatal("confirming a non-pending annotation must fail")
	}
}
