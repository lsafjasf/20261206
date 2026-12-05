package store

import (
	"testing"

	"riskguard/internal/policy"
)

func TestAppendAndGet(t *testing.T) {
	archive := New()
	records := []policy.Record{
		{Request: policy.Request{ID: "r2", GroupID: "g"}, Decision: policy.DecisionDeny},
		{Request: policy.Request{ID: "r1", GroupID: "g"}, Decision: policy.DecisionAllow},
	}
	archive.Append("b1", policy.V1, "2026-12-06T00:00:00Z", records[:1])
	archive.Append("b1", policy.V1, "2026-12-06T00:00:00Z", records[1:])

	batch, err := archive.Get("b1")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Records) != 2 || batch.Policy != policy.V1 {
		t.Fatalf("append did not retain both records: %+v", batch)
	}

	if _, err := archive.Get("missing"); err == nil {
		t.Fatal("expected error for unknown batch")
	}
}

func TestListPreservesInsertionOrder(t *testing.T) {
	archive := New()
	archive.Append("b2", policy.V2, "t", nil)
	archive.Append("b1", policy.V1, "t", nil)
	batches := archive.List()
	if len(batches) != 2 || batches[0].ID != "b2" || batches[1].ID != "b1" {
		t.Fatalf("order not preserved: %+v", batches)
	}
}

func TestSortedRecordIDs(t *testing.T) {
	records := []policy.Record{
		{Request: policy.Request{ID: "b"}},
		{Request: policy.Request{ID: "a"}},
		{Request: policy.Request{ID: "c"}},
	}
	ids := SortedRecordIDs(records)
	if len(ids) != 3 || ids[0] != "a" || ids[2] != "c" {
		t.Fatalf("sort failed: %v", ids)
	}
}
