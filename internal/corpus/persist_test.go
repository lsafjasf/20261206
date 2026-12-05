package corpus

import "testing"

func TestPersistAndReloadRetainsHistoryAndEvidence(t *testing.T) {
	path := t.TempDir() + "/corpus.json"
	store := NewStore(path)
	if err := store.Load(); err != nil {
		t.Fatalf("initial load: %v", err)
	}
	clock := testClock()
	svc := NewService(store, NewMockRunner(nil, clock), clock)

	sample, err := svc.AddSample(sampleInput("fp-refuse-persist"))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, updated, err := svc.RunSample(sample.ID); err != nil {
		t.Fatalf("run: %v", err)
	} else if updated.Status != StatusInvalidated {
		t.Fatalf("expected invalidated, got %s", updated.Status)
	}
	if _, err := svc.Withdraw(sample.ID, "cleanup"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}

	reloaded := NewStore(path)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	svc2 := NewService(reloaded, NewMockRunner(nil, testClock()), testClock())
	got, err := svc2.GetSample(sample.ID)
	if err != nil {
		t.Fatalf("get after reload: %v", err)
	}
	if got.Status != StatusWithdrawn || got.IsEffective {
		t.Fatalf("reloaded state mismatch: %+v", got)
	}
	if len(got.History) < 3 {
		t.Fatalf("expected full change history retained, got %d records", len(got.History))
	}
	evs, err := svc2.ListEvidence(sample.ID)
	if err != nil {
		t.Fatalf("evidence after reload: %v", err)
	}
	if len(evs) != 1 || evs[0].Outcome != OutcomeRefused {
		t.Fatalf("reloaded evidence mismatch: %+v", evs)
	}

	records := svc2.ListRecords("")
	if len(records) != 1 || records[0].EvidenceCount != 1 {
		t.Fatalf("records view mismatch: %+v", records)
	}
	if records[0].LatestEvidence == nil || records[0].LatestEvidence.Outcome != OutcomeRefused {
		t.Fatalf("latest evidence missing or wrong: %+v", records[0].LatestEvidence)
	}
}
