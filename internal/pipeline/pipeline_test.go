package pipeline_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/pipeline"
	"designspec/internal/snapshotbuild"
)

func fixedDate(s string) time.Time {
	t, err := time.ParseInLocation(domain.DateLayout, s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRunWritesSnapshotAndArtifacts(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	asOf := fixedDate("2026-12-06")
	out, err := pipeline.Run(ds, pipeline.Options{
		AsOf: asOf, GeneratedAt: asOf.Add(12 * time.Hour),
		ArtifactDir: dir, WriteTrace: true,
	})
	if err != nil {
		t.Fatalf("pipeline run: %v", err)
	}

	expected := []string{
		filepath.Join(dir, "retrieval", "retrieval-report.json"),
		filepath.Join(dir, "validation", "validation-report.json"),
		filepath.Join(dir, "recheck", "version-switch-recheck.json"),
		filepath.Join(dir, "snapshots", snapshotbuild.SnapshotFileName),
		filepath.Join(dir, "snapshots", snapshotbuild.SnapshotFileName+".sha256"),
		filepath.Join(dir, "trace.jsonl"),
	}
	for _, p := range expected {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected artifact %s: %v", p, err)
		}
	}

	ok, err := snapshotbuild.VerifySidecar(out.SnapshotRec.Path)
	if err != nil || !ok {
		t.Fatalf("sidecar verification failed: ok=%v err=%v", ok, err)
	}
	if out.Document.Digest == "" || out.Document.Schema != "designspec/json-snapshot/v1" {
		t.Fatalf("snapshot document missing digest/schema: %+v", out.Document)
	}
	if len(out.Suite.Scenarios) != 6 {
		t.Fatalf("expected 6 scenarios, got %d", len(out.Suite.Scenarios))
	}
	if out.Recheck.Summary.TotalCheckItems != 7 {
		t.Fatalf("expected 7 recheck items, got %d", out.Recheck.Summary.TotalCheckItems)
	}

	traceBytes, err := os.ReadFile(out.TracePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(traceBytes) == 0 {
		t.Fatal("trace.jsonl is empty")
	}
}

func TestRunInMemoryWithoutArtifacts(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	out, err := pipeline.Run(ds, pipeline.Options{AsOf: fixedDate("2026-12-06")})
	if err != nil {
		t.Fatal(err)
	}
	if out.Document == nil || len(out.Document.RetrievalScenarios) != 6 {
		t.Fatal("in-memory run should still build the document")
	}
	if len(out.Artifacts) != 0 {
		t.Fatalf("no artifacts should be written without dir, got %d", len(out.Artifacts))
	}
}
