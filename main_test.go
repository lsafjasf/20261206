package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func seedSamples(st *store, task, version string, n int, correct func(i int) bool, conf func(i int) float64) {
	for i := 0; i < n; i++ {
		st.addSample(Sample{Task: task, Version: version, Confidence: conf(i), Correct: correct(i)})
	}
}

func TestInsufficientSamplesRefuseOrEscalate(t *testing.T) {
	st := newStore()
	st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.8, MinSamples: 10, InsufficientMode: DecisionRefuse})
	d := st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.9)
	if d.Outcome != DecisionRefuse {
		t.Fatalf("want refuse, got %s", d.Outcome)
	}
	st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.8, MinSamples: 10, InsufficientMode: DecisionEscalate})
	d = st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.9)
	if d.Outcome != DecisionEscalate {
		t.Fatalf("want escalate, got %s", d.Outcome)
	}
	if len(st.review) != 2 {
		t.Fatalf("want 2 review items, got %d", len(st.review))
	}
}

func TestCalibratedGateOutcomes(t *testing.T) {
	st := newStore()
	st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.7, MinSamples: 5, InsufficientMode: DecisionEscalate})
	// High-confidence bin: always correct. Low-confidence bin: never correct.
	seedSamples(st, "t", "v1", 20, func(i int) bool { return true }, func(i int) float64 { return 0.9 })
	seedSamples(st, "t", "v1", 20, func(i int) bool { return false }, func(i int) float64 { return 0.2 })

	d := st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.9)
	if d.Outcome != DecisionPass {
		t.Fatalf("want pass, got %s", d.Outcome)
	}
	d = st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.2)
	if d.Outcome != DecisionReject {
		t.Fatalf("want reject, got %s", d.Outcome)
	}
	// A confidence whose bin has no samples escalates.
	d = st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.55)
	if d.Outcome != DecisionEscalate {
		t.Fatalf("want escalate for empty bin, got %s", d.Outcome)
	}
}

func TestThresholdUpdateNotRetroactive(t *testing.T) {
	st := newStore()
	first := st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.7, MinSamples: 5, InsufficientMode: DecisionEscalate})
	seedSamples(st, "t", "v1", 20, func(i int) bool { return true }, func(i int) float64 { return 0.9 })
	d1 := st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.9)
	second := st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.999, MinSamples: 5, InsufficientMode: DecisionEscalate})
	d2 := st.evaluate(QueryRequest{Task: "t", Version: "v1", Query: "q"}, "a", 0.9)
	if d1.ThresholdSnapshot != first.ID {
		t.Fatalf("d1 snapshot rewritten: %s", d1.ThresholdSnapshot)
	}
	if d2.ThresholdSnapshot != second.ID {
		t.Fatalf("d2 should use new snapshot %s, got %s", second.ID, d2.ThresholdSnapshot)
	}
	if d1.Outcome != DecisionPass || d2.Outcome == DecisionPass {
		t.Fatalf("outcomes should differ after threshold change: %s vs %s", d1.Outcome, d2.Outcome)
	}
	// Historical decision stored in the log is unchanged.
	if st.decisions[0].Outcome != DecisionPass || st.decisions[0].ThresholdSnapshot != first.ID {
		t.Fatalf("history mutated: %+v", st.decisions[0])
	}
}

func TestAnomaliesRoutedToReview(t *testing.T) {
	st := newStore()
	kinds := st.addSample(Sample{Task: "t", Version: "v1", Confidence: 0.95, Correct: false, Source: "doc-1"})
	if len(kinds) == 0 || kinds[0] != AnomalyHighScoreError {
		t.Fatalf("want high_score_error, got %v", kinds)
	}
	kinds = st.addSample(Sample{Task: "t", Version: "v1", Confidence: 0.1, Correct: true, Source: "doc-2"})
	if len(kinds) == 0 || kinds[0] != AnomalyLowScoreCorrect {
		t.Fatalf("want low_score_correct, got %v", kinds)
	}
	if len(st.review) != 2 {
		t.Fatalf("want 2 review items, got %d", len(st.review))
	}
}

func TestSnapshotValidationAndFile(t *testing.T) {
	st := newStore()
	st.setThreshold(ThresholdSnapshot{Task: "t", Version: "v1", PassThreshold: 0.7, MinSamples: 10, InsufficientMode: DecisionEscalate})
	dir := t.TempDir()
	if _, _, err := st.writeSnapshot(dir, "t", "v1"); err == nil {
		t.Fatal("want insufficient samples error")
	}
	seedSamples(st, "t", "v1", 15, func(i int) bool { return i%4 != 0 }, func(i int) float64 { return 0.85 })
	path, snap, err := st.writeSnapshot(dir, "t", "v1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("snapshot file missing: %v", err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	var loaded Snapshot
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatalf("snapshot is not valid JSON: %v", err)
	}
	if loaded.SampleCount != 15 || len(loaded.ValidationChecks) == 0 {
		t.Fatalf("bad snapshot: %+v", loaded)
	}
	if snap.Threshold.ID != loaded.Threshold.ID {
		t.Fatalf("threshold mismatch")
	}
}

func TestMockVariedAndDeterministic(t *testing.T) {
	m := mockModel{}
	seen := map[float64]bool{}
	for _, q := range []string{"q1", "q2", "q3", "q4", "q5"} {
		_, c := m.answer("t", "v1", q)
		if c < 0.05 || c > 0.99 {
			t.Fatalf("confidence out of range: %f", c)
		}
		seen[c] = true
	}
	if len(seen) < 2 {
		t.Fatalf("mock should produce varied confidences, got %v", seen)
	}
	_, c1 := m.answer("t", "v1", "q1")
	_, c2 := m.answer("t", "v1", "q1")
	if c1 != c2 {
		t.Fatalf("mock not deterministic: %f vs %f", c1, c2)
	}
}

func TestWilsonInterval(t *testing.T) {
	lo, hi := wilsonInterval(0, 0)
	if lo != 0 || hi != 1 {
		t.Fatalf("empty interval: %f %f", lo, hi)
	}
	lo, hi = wilsonInterval(9, 10)
	if lo <= 0.5 || hi >= 1.0 {
		t.Fatalf("unexpected interval: %f %f", lo, hi)
	}
}
