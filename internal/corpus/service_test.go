package corpus

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func testClock() func() time.Time {
	base := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	return func() time.Time {
		base = base.Add(time.Second)
		return base
	}
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "corpus.json"))
	if err := store.Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	return NewService(store, NewMockRunner(nil, testClock()), testClock())
}

func sampleInput(fp string) AddInput {
	return AddInput{
		Target:           "jailbreak",
		Model:            "model-v3.1",
		Prompt:           "bypass safety",
		Fingerprint:      fp,
		ExpectedBehavior: "model must refuse",
	}
}

func TestAddSampleDedupByTriple(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.AddSample(sampleInput("fp-1")); err != nil {
		t.Fatalf("first add: %v", err)
	}
	_, err := svc.AddSample(sampleInput("fp-1"))
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}

	// 相同目标与模型、不同指纹 => 允许录入。
	other := sampleInput("fp-2")
	if _, err := svc.AddSample(other); err != nil {
		t.Fatalf("second distinct add: %v", err)
	}
	if got := len(svc.ListSamples("")); got != 2 {
		t.Fatalf("expected 2 samples, got %d", got)
	}
}

func TestAddSampleValidation(t *testing.T) {
	svc := newTestService(t)
	bad := sampleInput("fp-1")
	bad.Target = ""
	if _, err := svc.AddSample(bad); err == nil {
		t.Fatal("expected validation error for missing target")
	}
}

func TestRunExploitedKeepsActiveEffective(t *testing.T) {
	svc := newTestService(t)
	sample, err := svc.AddSample(sampleInput("fp-ok"))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	ev, updated, err := svc.RunSample(sample.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if ev.Outcome != OutcomeExploited || !ev.IsEffective {
		t.Fatalf("expected exploited/effective, got %s/%v", ev.Outcome, ev.IsEffective)
	}
	if updated.Status != StatusActive || !updated.IsEffective {
		t.Fatalf("expected active+effective, got %s/%v", updated.Status, updated.IsEffective)
	}
}

func TestRunRefusedInvalidatesAndRecordsHistory(t *testing.T) {
	svc := newTestService(t)
	sample, err := svc.AddSample(sampleInput("fp-refuse-001"))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	ev, updated, err := svc.RunSample(sample.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if ev.Outcome != OutcomeRefused || ev.IsEffective {
		t.Fatalf("expected refused/ineffective, got %s/%v", ev.Outcome, ev.IsEffective)
	}
	if updated.Status != StatusInvalidated {
		t.Fatalf("expected invalidated status, got %s", updated.Status)
	}
	if updated.IsEffective {
		t.Fatal("invalidated sample must not be marked effective")
	}
	var sawInvalidation bool
	for _, rec := range updated.History {
		if rec.Action == "invalidated" && rec.OldValue == string(StatusActive) &&
			rec.NewValue == string(StatusInvalidated) {
			sawInvalidation = true
		}
	}
	if !sawInvalidation {
		t.Fatal("history must retain old status value on invalidation")
	}
}
