package demo_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reviewgate/internal/demo"
	"reviewgate/internal/model"
)

func TestDemoWritesCompleteTraceableArtifacts(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 5, 19, 12, 34, 720624869, time.UTC)
	result, err := demo.Run(demo.Options{OutDir: dir, At: at})
	if err != nil {
		t.Fatal(err)
	}
	if result.Run.Summary.SamplesEvaluated != 5 || result.Run.Summary.AffectedSamples != 4 {
		t.Fatalf("summary = %+v", result.Run.Summary)
	}
	if result.Run.Summary.ExplainedFlips != 1 || result.Run.Summary.UnexplainedFlips != 2 {
		t.Fatalf("summary = %+v", result.Run.Summary)
	}
	if result.Access.FileMode != "0600" {
		t.Fatalf("access = %+v", result.Access)
	}
	info, err := os.Stat(result.Paths.Archive)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("archive mode = %04o", info.Mode().Perm())
	}

	var archive model.Archive
	readJSON(t, result.Paths.Archive, &archive)
	if len(archive.ShadowRuns) != 1 || len(archive.RollbackPoints) != 1 || len(archive.Reviews) != 2 {
		t.Fatalf("archive counts runs=%d rollbacks=%d reviews=%d",
			len(archive.ShadowRuns), len(archive.RollbackPoints), len(archive.Reviews))
	}
	if archive.Access.FileMode != "0600" || archive.Access.Actor != "demo-local-mock" {
		t.Fatalf("archive access = %+v", archive.Access)
	}
	if !archive.Calibration.UpdatedAt.Equal(at) {
		t.Fatalf("archive calibration time = %s", archive.Calibration.UpdatedAt)
	}

	var queue model.ReviewQueue
	readJSON(t, result.Paths.ReviewQueue, &queue)
	if len(queue.Reviews) != 2 {
		t.Fatalf("queue = %+v", queue)
	}

	lines := readLines(t, result.Paths.Receipts)
	if len(lines) != 5 {
		t.Fatalf("receipt lines = %d", len(lines))
	}
	for _, line := range lines {
		var receipt model.Receipt
		if err := json.Unmarshal([]byte(line), &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.Baseline.Rationale == "" || receipt.Candidate.Rationale == "" {
			t.Fatalf("receipt %s lost a scoring rationale", receipt.SampleID)
		}
	}
	if events := readLines(t, result.Paths.Events); len(events) != 1 {
		t.Fatalf("event lines = %d", len(events))
	}
}

func readJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		t.Fatal(err)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}
