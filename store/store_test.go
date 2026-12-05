package store

import (
	"testing"
	"time"

	"eventwake/domain"
	"eventwake/internal/jsonfile"
)

func sampleRequest(id string) domain.WakeRequest {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	return domain.WakeRequest{
		ID: id, EventID: "evt-1", Source: "local-mock", TenantID: "t-a", AgentID: "a1",
		Priority: domain.PriorityHigh, Risk: domain.RiskHigh, Version: 3,
		Status: domain.StatusQueued, EnqueuedAt: now, ExpiresAt: now.Add(time.Minute),
	}
}

func TestPendingRoundTrip(t *testing.T) {
	st := New(t.TempDir())
	want := []domain.WakeRequest{sampleRequest("w1"), sampleRequest("w2")}
	if err := st.SavePending(want); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := st.LoadPending()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(got) != 2 || got[0].ID != "w1" || got[1].Version != 3 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestLoadPendingMissingFile(t *testing.T) {
	st := New(t.TempDir())
	got, err := st.LoadPending()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty, got %+v", got)
	}
}

func TestProcessedAndDeadLetterAppend(t *testing.T) {
	st := New(t.TempDir())
	if err := st.AppendProcessed(ProcessedRecord{DedupKey: "k1", EventID: "e1", Source: "local-mock", Status: domain.StatusDuplicate, Version: 1}); err != nil {
		t.Fatalf("append processed: %v", err)
	}
	if err := st.AppendProcessed(ProcessedRecord{DedupKey: "k2", EventID: "e2", Source: "local-mock", Status: domain.StatusWoken, Version: 2}); err != nil {
		t.Fatalf("append processed 2: %v", err)
	}
	records, err := st.LoadProcessed()
	if err != nil {
		t.Fatalf("load processed: %v", err)
	}
	if len(records) != 2 || records[0].DedupKey != "k1" || records[1].Status != domain.StatusWoken {
		t.Fatalf("processed records mismatch: %+v", records)
	}

	if err := st.AppendDeadLetter(DeadLetter{Request: sampleRequest("w9"), Reason: "expired", RevalidateVersion: 3, At: "now"}); err != nil {
		t.Fatalf("append dead letter: %v", err)
	}
	letters, err := jsonfile.ReadJSONL[DeadLetter](st.DeadLetterPath)
	if err != nil {
		t.Fatalf("read dead letters: %v", err)
	}
	if len(letters) != 1 || letters[0].Reason != "expired" || letters[0].Request.Source != "local-mock" {
		t.Fatalf("dead letter mismatch: %+v", letters)
	}
}
