package mock_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"longtask/coordinator"
	"longtask/mock"
	"longtask/taskstore"
)

func TestRunScenarioEndToEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scenario")
	cfg := coordinator.Config{
		LeaseDuration:   10 * time.Second,
		ProgressTimeout: 25 * time.Second,
		SubtaskTimeout:  20 * time.Second,
	}
	report, state, err := mock.RunScenario(dir, cfg)
	if err != nil {
		t.Fatalf("scenario: %v", err)
	}

	for name, pass := range report.Assertions {
		if !pass {
			t.Errorf("assertion failed: %s", name)
		}
	}
	if report.StaleWritesRejected != 2 || report.DuplicateHeartbeats != 1 {
		t.Errorf("unexpected rejection/dup counts: %+v", report)
	}
	if state.Status != taskstore.StatusCompleted || state.Owner != "worker-B" {
		t.Errorf("unexpected final state: %s/%s", state.Status, state.Owner)
	}

	// 回执 JSONL 必须与状态文件中的回执一一对应，且每行都是合法 JSON。
	f, err := os.Open(filepath.Join(dir, state.TaskID+"-receipts.jsonl"))
	if err != nil {
		t.Fatalf("open receipts: %v", err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	ids := map[int64]bool{}
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var r taskstore.Receipt
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("invalid jsonl receipt: %v", err)
		}
		ids[r.ID] = true
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan receipts: %v", err)
	}
	if len(ids) != len(state.Receipts) {
		t.Fatalf("jsonl receipts %d != state receipts %d", len(ids), len(state.Receipts))
	}
}
