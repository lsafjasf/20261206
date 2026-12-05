package batch

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"batchsvc/internal/mock"
)

func newHarness(t *testing.T) (*Orchestrator, *mock.Server, string) {
	t.Helper()
	m := mock.New()
	m.SlowDelay = 250 * time.Millisecond
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	o := NewOrchestrator(NewStore(dir), srv.URL)
	o.CallTimeout = 100 * time.Millisecond
	return o, m, dir
}

func waitCheckpoint(t *testing.T, o *Orchestrator, id string) *Checkpoint {
	t.Helper()
	o.Wait(id)
	cp, err := o.Checkpoint(id)
	if err != nil {
		t.Fatalf("load checkpoint: %v", err)
	}
	return cp
}

func TestMixedResultsSplitByKey(t *testing.T) {
	o, m, dir := newHarness(t)
	_, err := o.Submit(Request{
		BatchID: "b1", CallerID: "caller-1", RunID: "run-1",
		Items: []Item{
			{Key: "ok-1", Tool: "search"},
			{Key: "reject-1", Tool: "search"},
			{Key: "slow-1", Tool: "search"},
			{Key: "dup-1", Tool: "search"},
		},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	cp := waitCheckpoint(t, o, "b1")

	want := map[string]Status{
		"ok-1":     StatusSuccess,
		"reject-1": StatusRejected,
		"slow-1":   StatusSuccess,
		"dup-1":    StatusSuccess,
	}
	for key, status := range want {
		if got := cp.Results[key].Status; got != status {
			t.Errorf("key %s: got %s, want %s (%s)", key, got, status, cp.Results[key].Detail)
		}
	}
	if cp.Results["slow-1"].Detail != "recovered by reconciliation" {
		t.Errorf("slow-1 detail = %q", cp.Results["slow-1"].Detail)
	}

	if _, err := os.Stat(filepath.Join(dir, "batches", "b1", "checkpoint.json")); err != nil {
		t.Errorf("checkpoint file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "batches", "b1", "success", "ok-1.json")); err != nil {
		t.Errorf("evidence file: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "batches", "b1", "errors", "reject-1.json"))
	if err != nil {
		t.Fatalf("error file: %v", err)
	}
	if !json.Valid(raw) {
		t.Errorf("stored error response is not JSON: %s", raw)
	}

	recs := m.Records("dup-1")
	if len(recs) != 2 {
		t.Fatalf("dup-1 records = %d, want 2", len(recs))
	}
	for _, rec := range recs {
		if rec.CallerID != "caller-1" || rec.RunID != "run-1" {
			t.Errorf("record caller/run = %s/%s", rec.CallerID, rec.RunID)
		}
	}
}
