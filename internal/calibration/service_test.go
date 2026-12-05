package calibration

import (
	"errors"
	"testing"
)

func newTestStore(t *testing.T, samples int) *Store {
	t.Helper()
	dir := t.TempDir()
	cfg := DefaultMockConfig()
	cfg.Count = samples
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := SeedStore(store, cfg); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestChangeThresholdObserveOnly(t *testing.T) {
	store := newTestStore(t, MinSampleSize-1)
	svc := NewService(store)
	_, err := svc.ChangeThreshold("review-v2", 0.6)
	if !errors.Is(err, ErrObserveOnly) {
		t.Fatalf("err = %v, want ErrObserveOnly", err)
	}
	if got := store.Thresholds.Active["review-v2"]; got != 0.5 {
		t.Fatalf("threshold changed to %v under observe-only", got)
	}
	if len(store.Thresholds.History) != 0 {
		t.Fatal("observe-only attempt must not write history")
	}
}

func TestChangeThresholdPreservesOldJudgments(t *testing.T) {
	store := newTestStore(t, 60)
	svc := NewService(store)
	change, err := svc.ChangeThreshold("review-v2", 0.6)
	if err != nil {
		t.Fatal(err)
	}
	if change.Preserved == 0 {
		t.Fatal("expected frozen judgments before threshold change")
	}
	if got := store.Thresholds.Active["review-v2"]; got != 0.6 {
		t.Fatalf("active threshold = %v", got)
	}
	// Frozen judgments keep the old threshold and decision.
	for _, j := range svc.Judgments() {
		if j.Version != "review-v2" {
			continue
		}
		if j.Threshold != 0.5 {
			t.Fatalf("frozen judgment threshold = %v, want 0.5", j.Threshold)
		}
		want := "reject"
		if j.Score >= 0.5 {
			want = "approve"
		}
		if j.Decision != want {
			t.Fatalf("judgment %+v decision = %s, want %s", j, j.Decision, want)
		}
	}
	// A second change freezes nothing new under the same old threshold set.
	if _, err := svc.ChangeThreshold("review-v2", 0.7); err != nil {
		t.Fatal(err)
	}
	if len(store.Thresholds.History) != 2 {
		t.Fatalf("history = %d entries", len(store.Thresholds.History))
	}
}

func TestMockGeneratorDeterministicAndMixed(t *testing.T) {
	cfg := DefaultMockConfig()
	a := GenerateMockSamples(cfg)
	b := GenerateMockSamples(cfg)
	if len(a) != cfg.Count || len(b) != cfg.Count {
		t.Fatalf("counts %d/%d", len(a), len(b))
	}
	var low, swapped int
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("sample %d differs between runs", i)
		}
		if a[i].Confidence == "low" {
			low++
		}
		if (a[i].OldScore-0.5)*(a[i].NewScore-0.5) < 0 {
			swapped++
		}
	}
	if low == 0 || swapped == 0 {
		t.Fatalf("mock lacks variety: low=%d swapped=%d", low, swapped)
	}
}
