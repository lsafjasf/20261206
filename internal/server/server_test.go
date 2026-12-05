package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261206/internal/auth"
	"github.com/lsafjasf/20261206/internal/mock"
	"github.com/lsafjasf/20261206/internal/model"
	"github.com/lsafjasf/20261206/internal/relocate"
	"github.com/lsafjasf/20261206/internal/store"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	batchDir := filepath.Join(dir, "batches")
	doc := mock.NewDocument()
	st, err := store.New(batchDir, doc, mock.NewVersions(), mock.NewAnnotations())
	if err != nil {
		t.Fatal(err)
	}
	srv := New(st, relocate.NewEngine(mock.NewVersions()), auth.NewDirectory(doc))
	return srv, batchDir
}

func do(t *testing.T, h http.Handler, method, path, user string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if user != "" {
		req.Header.Set("X-User-ID", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthRequiredAndScannedRestriction(t *testing.T) {
	srv, _ := newTestServer(t)

	rec := do(t, srv, http.MethodGet, "/api/documents/current", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing user header = %d, want 401", rec.Code)
	}

	rec = do(t, srv, http.MethodGet, "/api/versions/doc-1-v3", "alice", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reviewer scanned access = %d, want 403", rec.Code)
	}

	rec = do(t, srv, http.MethodGet, "/api/versions/doc-1-v3", "carol", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("coordinator scanned access = %d, want 200", rec.Code)
	}
}

func TestRelocationFlow(t *testing.T) {
	srv, batchDir := newTestServer(t)

	// Reviewers cannot run relocation.
	rec := do(t, srv, http.MethodPost, "/api/relocations", "alice", map[string]string{
		"fromVersion": "doc-1-v1",
		"toVersion":   "doc-1-v2",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reviewer relocate = %d, want 403", rec.Code)
	}

	// Coordinator runs the batch.
	rec = do(t, srv, http.MethodPost, "/api/relocations", "carol", map[string]string{
		"fromVersion": "doc-1-v1",
		"toVersion":   "doc-1-v2",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("relocate = %d body=%s", rec.Code, rec.Body.String())
	}
	var batch model.Batch
	if err := json.Unmarshal(rec.Body.Bytes(), &batch); err != nil {
		t.Fatal(err)
	}
	if batch.Handler != "carol" || len(batch.Items) == 0 {
		t.Fatalf("batch content wrong: %+v", batch)
	}

	// A JSON file per batch must exist on disk.
	if matches, _ := filepath.Glob(filepath.Join(batchDir, "*.json")); len(matches) != 1 {
		t.Fatalf("expected one batch JSON file, got %v", matches)
	}

	// Side-by-side view shows old annotation text and current paragraphs.
	rec = do(t, srv, http.MethodGet, "/api/compare/doc-1-v2", "alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compare = %d", rec.Code)
	}
	var rows []model.SideBySideRow
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(mock.NewAnnotations()) {
		t.Fatalf("compare rows = %d, want %d", len(rows), len(mock.NewAnnotations()))
	}
	for _, row := range rows {
		if row.OldText == "" {
			t.Fatalf("row %s missing old text", row.AnnotationID)
		}
	}

	// Confirm a pending annotation (ann-2 has a fuzzy candidate).
	var pendingID string
	for _, id := range batch.PendingIDs {
		if id == "ann-2" {
			pendingID = id
		}
	}
	if pendingID == "" {
		t.Fatal("ann-2 should be pending in the batch")
	}
	rec = do(t, srv, http.MethodPost, "/api/confirmations", "carol", model.Confirmation{
		AnnotationID: pendingID,
		VersionID:    "doc-1-v2",
		ParagraphID:  "v2-p6",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated model.Annotation
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Status != model.StatusRelocated || updated.Current.ParagraphID != "v2-p6" {
		t.Fatalf("confirmation failed: %+v", updated)
	}
}

func TestScannedRelocationRequiresCoordinator(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodPost, "/api/relocations", "alice", map[string]string{
		"fromVersion": "doc-1-v1",
		"toVersion":   "doc-1-v3",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reviewer scanned relocate = %d, want 403", rec.Code)
	}
}
