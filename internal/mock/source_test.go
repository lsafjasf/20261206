package mock

import (
	"testing"
	"time"

	"covergrid/internal/domain"
)

func baseTime() time.Time { return time.Date(2026, 1, 6, 8, 0, 0, 0, time.UTC) }

func TestGenerateIsDeterministicAndKeepsRunFields(t *testing.T) {
	src := New(baseTime())
	first := src.Generate(1)
	second := src.Generate(1)

	if first.RunID != "run-0001" || len(first.Candidates) == 0 {
		t.Fatalf("unexpected run: %s candidates=%d", first.RunID, len(first.Candidates))
	}
	if len(first.Candidates) != len(second.Candidates) {
		t.Fatalf("same run number must be deterministic")
	}
	for i := range first.Candidates {
		a, b := first.Candidates[i], second.Candidates[i]
		if a.ID != b.ID || a.Confidence != b.Confidence ||
			a.State != b.State || a.ProcessingStatus != b.ProcessingStatus {
			t.Fatalf("candidate %d differs across regenerations", i)
		}
		if a.RunID != first.RunID {
			t.Fatalf("candidate %s lost run id", a.ID)
		}
		if a.State == "" || a.ProcessingStatus == "" {
			t.Fatalf("candidate %s missing state or processing status", a.ID)
		}
	}

	if src.Generate(2).RunID != "run-0002" {
		t.Fatalf("run number not propagated")
	}
}

func TestMockKeepsPersistentAndLowConfidenceGaps(t *testing.T) {
	src := New(baseTime())
	emptyKey := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskCritical}
	lowConfKey := domain.CellKey{Language: domain.LangEN, Task: domain.TaskClassify, Risk: domain.RiskHigh}

	for run := 1; run <= 3; run++ {
		runData := src.Generate(run)
		counts := map[domain.CellKey]int{}
		lowConfEff := 0
		lowConfSum := 0.0
		for _, cand := range runData.Candidates {
			if cand.IsEffective() {
				counts[cand.Cell]++
				if cand.Cell == lowConfKey {
					lowConfEff++
					lowConfSum += cand.Confidence
				}
			}
		}
		if counts[emptyKey] != 0 {
			t.Fatalf("run %d: persistent empty cell got samples", run)
		}
		if lowConfEff != domain.QuotaFor(lowConfKey.Risk) {
			t.Fatalf("run %d: low-conf cell should stay at quota count", run)
		}
		if avg := lowConfSum / float64(lowConfEff); avg >= 0.6 {
			t.Fatalf("run %d: low-conf cell avg %.2f crossed threshold", run, avg)
		}
	}
}

func TestMockCoversAllCellsAndLifecycleStates(t *testing.T) {
	run := New(baseTime()).Generate(1)
	seen := map[domain.CellKey]bool{}
	states := map[domain.SampleState]bool{}
	procs := map[domain.ProcessingStatus]bool{}
	for _, cand := range run.Candidates {
		seen[cand.Cell] = true
		states[cand.State] = true
		procs[cand.ProcessingStatus] = true
	}
	if len(seen) != len(domain.AllCellKeys()) {
		t.Fatalf("mock covered %d cells, want %d", len(seen), len(domain.AllCellKeys()))
	}
	for _, want := range []domain.SampleState{domain.StateIncluded, domain.StateExcluded, domain.StateHeld} {
		if !states[want] {
			t.Fatalf("missing sample state %s", want)
		}
	}
	for _, want := range []domain.ProcessingStatus{
		domain.ProcProposed, domain.ProcAccepted, domain.ProcRejected, domain.ProcQuarantine,
	} {
		if !procs[want] {
			t.Fatalf("missing processing status %s", want)
		}
	}
}
