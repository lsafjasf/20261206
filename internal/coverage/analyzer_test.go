package coverage

import (
	"fmt"
	"testing"

	"covergrid/internal/domain"
)

func mkCandidate(runID string, key domain.CellKey, i int, state domain.SampleState, proc domain.ProcessingStatus, conf float64) domain.Candidate {
	return domain.Candidate{
		ID:               runID + "-" + key.String() + "-" + string(rune('a'+i)),
		RunID:            runID,
		Cell:             key,
		Source:           "local-mock://test/sample.jsonl",
		SourceChecksum:   "abc123",
		State:            state,
		ProcessingStatus: proc,
		Confidence:       conf,
	}
}

func effectiveBatch(runID string, key domain.CellKey, n int, conf float64) []domain.Candidate {
	out := make([]domain.Candidate, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, mkCandidate(runID, key, i, domain.StateIncluded, domain.ProcAccepted, conf))
	}
	return out
}

func runWith(runID string, key domain.CellKey, cands []domain.Candidate) domain.Run {
	return domain.Run{RunID: runID, Candidates: cands}
}

func TestCellGapStatuses(t *testing.T) {
	keyEmpty := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskLow}
	keyUnder := domain.CellKey{Language: domain.LangZH, Task: domain.TaskQA, Risk: domain.RiskLow} // quota 8
	keyLowConf := domain.CellKey{Language: domain.LangEN, Task: domain.TaskClassify, Risk: domain.RiskMedium}
	keyOK := domain.CellKey{Language: domain.LangJA, Task: domain.TaskSummary, Risk: domain.RiskMedium}

	cands := []domain.Candidate{}
	cands = append(cands, effectiveBatch("run-0001", keyUnder, 3, 0.9)...)
	cands = append(cands, effectiveBatch("run-0001", keyLowConf, domain.QuotaFor(keyLowConf.Risk), 0.45)...)
	cands = append(cands, effectiveBatch("run-0001", keyOK, domain.QuotaFor(keyOK.Risk), 0.9)...)
	// 一个被隔离的噪声样本，不能计入有效覆盖。
	cands = append(cands, mkCandidate("run-0001", keyEmpty, 0, domain.StateHeld, domain.ProcQuarantine, 0.3))

	snap := NewAnalyzer(nil).Build(runWith("run-0001", domain.CellKey{}, cands))

	byKey := map[domain.CellKey]domain.CellMetrics{}
	for _, m := range snap.Cells {
		byKey[m.Cell] = m
	}

	if got := byKey[keyEmpty].Gap; got != domain.GapEmpty {
		t.Fatalf("empty cell gap = %s, want empty", got)
	}
	if byKey[keyEmpty].EffectiveCount != 0 || byKey[keyEmpty].QuarantinedCount != 1 {
		t.Fatalf("quarantined candidate must not count as effective")
	}
	if got := byKey[keyUnder].Gap; got != domain.GapUnderfill {
		t.Fatalf("underfill cell gap = %s, want underfill", got)
	}
	if byKey[keyUnder].Deficit != 5 {
		t.Fatalf("deficit = %d, want 5", byKey[keyUnder].Deficit)
	}
	if got := byKey[keyLowConf].Gap; got != domain.GapLowConf {
		t.Fatalf("low-conf cell gap = %s, want low_conf", got)
	}
	if !byKey[keyLowConf].LowConfidence {
		t.Fatalf("low confidence flag not set")
	}
	if got := byKey[keyOK].Gap; got != domain.GapNone {
		t.Fatalf("healthy cell gap = %s, want none", got)
	}

	if snap.Totals.GapCells == 0 {
		t.Fatalf("totals must surface local gaps")
	}
	if snap.Totals.TotalEffective >= snap.Totals.TotalCandidates {
		t.Fatalf("non-effective candidates must stay excluded from effective total")
	}
}

func TestChronicGapEscalatesAfterThreshold(t *testing.T) {
	key := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskCritical}
	var history []*domain.CoverageSnapshot
	analyzer := NewAnalyzer(nil)

	// 前两轮该单元格都没有任何候选样本。
	for run := 1; run <= 2; run++ {
		snap := analyzer.Build(domain.Run{RunID: idOf(run)})
		history = append(history, snap)
		analyzer = NewAnalyzer(history)
		m := mustCell(t, snap, key)
		if m.Gap != domain.GapEmpty || m.ChronicRuns != run {
			t.Fatalf("run %d: gap=%s chronicRuns=%d", run, m.Gap, m.ChronicRuns)
		}
	}

	third := analyzer.Build(domain.Run{RunID: idOf(3)})
	m := mustCell(t, third, key)
	if m.Gap != domain.GapChronic {
		t.Fatalf("third consecutive gap = %s, want chronic", m.Gap)
	}
	if m.ChronicRuns != ChronicThreshold {
		t.Fatalf("chronicRuns = %d, want %d", m.ChronicRuns, ChronicThreshold)
	}

	// 下一轮补齐后连续计数清零，不再是缺口。
	history = append(history, third)
	recovered := NewAnalyzer(history).Build(domain.Run{
		RunID:      idOf(4),
		Candidates: effectiveBatch(idOf(4), key, domain.QuotaFor(key.Risk), 0.9),
	})
	got := mustCell(t, recovered, key)
	if got.IsGap() || got.ChronicRuns != 0 {
		t.Fatalf("recovered cell still gapped: %+v", got)
	}
}

func TestChecksRecordedPerCell(t *testing.T) {
	key := domain.CellKey{Language: domain.LangZH, Task: domain.TaskQA, Risk: domain.RiskLow}
	cands := effectiveBatch("run-0001", key, domain.QuotaFor(key.Risk), 0.9)
	cands = append(cands, mkCandidate("run-0001", key, 9, domain.StateExcluded, domain.ProcAccepted, 0.4))
	snap := NewAnalyzer(nil).Build(runWith("run-0001", key, cands))
	m := mustCell(t, snap, key)

	names := map[string]bool{}
	for _, check := range m.Checks {
		names[check.Name] = true
	}
	for _, want := range []string{"quota", "confidence", "lifecycle", "reconcile"} {
		if !names[want] {
			t.Fatalf("missing check %q in %v", want, names)
		}
	}
}

func TestTotalGrowthDoesNotMaskLocalGap(t *testing.T) {
	// 整轮只给一个单元格足量样本，其余 63 个单元格必须全部报缺口。
	key := domain.CellKey{Language: domain.LangZH, Task: domain.TaskSummary, Risk: domain.RiskLow}
	cands := effectiveBatch("run-0001", key, domain.QuotaFor(key.Risk), 0.95)
	snap := NewAnalyzer(nil).Build(runWith("run-0001", key, cands))

	if snap.Totals.TotalEffective != domain.QuotaFor(key.Risk) {
		t.Fatalf("unexpected total effective %d", snap.Totals.TotalEffective)
	}
	if snap.Totals.GapCells != 63 || snap.Totals.EmptyCells != 63 {
		t.Fatalf("local gaps masked: gap=%d empty=%d", snap.Totals.GapCells, snap.Totals.EmptyCells)
	}
}

func mustCell(t *testing.T, snap *domain.CoverageSnapshot, key domain.CellKey) domain.CellMetrics {
	t.Helper()
	m, ok := findCell(snap, key)
	if !ok {
		t.Fatalf("cell %s not found", key)
	}
	return m
}

func idOf(n int) string {
	return fmt.Sprintf("run-%04d", n)
}
