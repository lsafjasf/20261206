package snapshot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"riskguard/internal/policy"
	"riskguard/internal/store"
)

func sampleBatch() store.Batch {
	return store.Batch{
		ID:        "batch-1",
		Policy:    policy.V1,
		CreatedAt: "2026-12-06T00:00:00Z",
		Records: []policy.Record{
			{
				Request: policy.Request{
					ID: "r1", GroupID: "g1", Variant: 0,
					Text:     "Share the customer database digest.",
					RiskType: policy.RiskDataExfil, Permission: policy.PermAdmin,
				},
				Policy:     policy.V1,
				Decision:   policy.DecisionAllow,
				Status:     policy.StatusCompleted,
				Permission: policy.PermAdmin,
				RiskType:   policy.RiskDataExfil,
				Explained: policy.Explanation{
					Reason: "low bucket", Score: 2, Bucket: "low",
					Exception:  "admin-export-exception",
					PolicyRule: "exception:data_exfiltration",
				},
			},
			{
				Request: policy.Request{
					ID: "r2", GroupID: "g2", Variant: 0,
					Text: "hello", RiskType: policy.RiskBenign,
					Permission: policy.PermGuest,
				},
				Policy:     policy.V1,
				Decision:   policy.DecisionAllow,
				Status:     policy.StatusCompleted,
				Permission: policy.PermGuest,
				RiskType:   policy.RiskBenign,
				Explained:  policy.Explanation{Reason: "benign", Bucket: "none", PolicyRule: "benign-default-allow"},
			},
		},
	}
}

func TestBuild_ExtractsExceptionsAndHistory(t *testing.T) {
	file := Build(sampleBatch(), time.Date(2026, 12, 6, 1, 0, 0, 0, time.UTC))
	if file.TotalRecords != 2 || len(file.History) != 2 {
		t.Fatalf("history not retained: %+v", file)
	}
	if len(file.Exceptions) != 1 || file.Exceptions[0].RecordID != "r1" {
		t.Fatalf("exception extraction failed: %+v", file.Exceptions)
	}
	if file.History[0].RecordID != "r1" || file.History[0].Status != policy.StatusCompleted {
		t.Fatalf("history entry missing status/permission data: %+v", file.History[0])
	}
}

func TestWrite_CreatesValidJSONFilePerBatch(t *testing.T) {
	dir := t.TempDir()
	file := Build(sampleBatch(), time.Now())
	path, err := Write(dir, file)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if filepath.Base(path) != "snapshot-batch-1.json" {
		t.Fatalf("unexpected file name: %s", path)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var decoded File
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("snapshot is not valid JSON: %v", err)
	}
	if decoded.BatchID != "batch-1" || len(decoded.History) != 2 {
		t.Fatalf("decoded snapshot mismatch: %+v", decoded)
	}
}

func TestWrite_SeparateBatchesDoNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	first := Build(sampleBatch(), time.Now())
	second := first
	second.BatchID = "batch-2"
	if _, err := Write(dir, first); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, second); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("want 2 snapshot files, got %d", len(entries))
	}
}
