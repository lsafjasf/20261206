// Package coverage 实现多维覆盖矩阵的缺口分析、校验记录与快照对照。
package coverage

import (
	"fmt"
	"math"
	"time"

	"covergrid/internal/domain"
)

// ChronicThreshold 是连续多少轮存在缺口即标记为长期缺口。
const ChronicThreshold = 3

const lowConfidenceFloor = 0.6

// Analyzer 基于历史快照识别局部与长期缺口。
type Analyzer struct {
	history map[string]*domain.CoverageSnapshot // runId -> 快照
	order   []string
}

// NewAnalyzer 创建分析器并载入按时间排列的历史快照。
func NewAnalyzer(snapshots []*domain.CoverageSnapshot) *Analyzer {
	a := &Analyzer{history: map[string]*domain.CoverageSnapshot{}}
	for _, snap := range snapshots {
		if snap == nil {
			continue
		}
		a.history[snap.RunID] = snap
		a.order = append(a.order, snap.RunID)
	}
	return a
}

// Build 为一次运行生成完整覆盖快照。
func (a *Analyzer) Build(run domain.Run) *domain.CoverageSnapshot {
	now := time.Now().UTC()
	candidatesByCell := map[domain.CellKey][]domain.Candidate{}
	for _, cand := range run.Candidates {
		candidatesByCell[cand.Cell] = append(candidatesByCell[cand.Cell], cand)
	}

	cells := make([]domain.CellMetrics, 0, len(domain.AllCellKeys()))
	for _, key := range domain.AllCellKeys() {
		cells = append(cells, a.buildCell(key, candidatesByCell[key]))
	}

	snap := &domain.CoverageSnapshot{
		SchemaVersion: domain.SchemaVersion,
		RunID:         run.RunID,
		PrevRunID:     a.previousRunID(),
		GeneratedAt:   now,
		DimensionDefs: domain.DimensionDefs{
			Languages: domain.Languages(),
			Tasks:     domain.Tasks(),
			Risks:     domain.RiskLevels(),
		},
		Cells:  cells,
		Totals: summarize(cells, run.Candidates),
	}
	return snap
}

func (a *Analyzer) buildCell(key domain.CellKey, candidates []domain.Candidate) domain.CellMetrics {
	m := domain.CellMetrics{
		Cell:   key,
		Quota:  domain.QuotaFor(key.Risk),
		Checks: []domain.CheckResult{},
	}

	var confSum float64
	for _, cand := range candidates {
		m.CandidateCount++
		switch cand.State {
		case domain.StateExcluded:
			m.ExcludedCount++
		case domain.StateHeld:
			m.HeldCount++
		}
		switch cand.ProcessingStatus {
		case domain.ProcRejected:
			m.RejectedCount++
		case domain.ProcQuarantine:
			m.QuarantinedCount++
		}
		if cand.IsEffective() {
			m.EffectiveCount++
			confSum += cand.Confidence
		}
	}
	if m.EffectiveCount > 0 {
		m.AvgConfidence = round2(confSum / float64(m.EffectiveCount))
	}
	m.LowConfidence = m.EffectiveCount > 0 && m.AvgConfidence < lowConfidenceFloor
	m.Deficit = max(0, m.Quota-m.EffectiveCount)

	switch {
	case m.EffectiveCount == 0:
		m.Gap = domain.GapEmpty
	case m.Deficit > 0:
		m.Gap = domain.GapUnderfill
	case m.LowConfidence:
		m.Gap = domain.GapLowConf
	default:
		m.Gap = domain.GapNone
	}

	m.ChronicRuns = a.chronicRuns(key, m.IsGap())
	if m.ChronicRuns >= ChronicThreshold {
		m.Gap = domain.GapChronic
	}

	m.Checks = append(m.Checks,
		checkQuota(m),
		checkConfidence(m),
		checkLifecycle(m),
		checkReconcile(m, candidates),
	)
	return m
}

func checkQuota(m domain.CellMetrics) domain.CheckResult {
	switch {
	case m.EffectiveCount == 0:
		return domain.CheckResult{
			Name:   "quota",
			Status: domain.CheckFail,
			Detail: fmt.Sprintf("单元格无有效样本，配额 %d 完全未覆盖", m.Quota),
		}
	case m.Deficit > 0:
		return domain.CheckResult{
			Name:   "quota",
			Status: domain.CheckFail,
			Detail: fmt.Sprintf("有效样本 %d 低于配额 %d，缺口 %d", m.EffectiveCount, m.Quota, m.Deficit),
		}
	default:
		return domain.CheckResult{
			Name:   "quota",
			Status: domain.CheckPass,
			Detail: fmt.Sprintf("有效样本 %d 达到配额 %d", m.EffectiveCount, m.Quota),
		}
	}
}

func checkConfidence(m domain.CellMetrics) domain.CheckResult {
	switch {
	case m.EffectiveCount == 0:
		return domain.CheckResult{
			Name:   "confidence",
			Status: domain.CheckWarn,
			Detail: "无有效样本，置信度不可计算",
		}
	case m.LowConfidence:
		return domain.CheckResult{
			Name:   "confidence",
			Status: domain.CheckWarn,
			Detail: fmt.Sprintf("平均置信度 %.2f 低于阈值 %.2f，标记低置信区域", m.AvgConfidence, lowConfidenceFloor),
		}
	default:
		return domain.CheckResult{
			Name:   "confidence",
			Status: domain.CheckPass,
			Detail: fmt.Sprintf("平均置信度 %.2f 达标", m.AvgConfidence),
		}
	}
}

func checkLifecycle(m domain.CellMetrics) domain.CheckResult {
	blocked := m.ExcludedCount + m.HeldCount + m.RejectedCount + m.QuarantinedCount
	if blocked == 0 {
		return domain.CheckResult{
			Name:   "lifecycle",
			Status: domain.CheckPass,
			Detail: "没有被剔除、暂挂、拒绝或隔离的候选样本",
		}
	}
	status := domain.CheckWarn
	if m.QuarantinedCount > 0 || m.RejectedCount > 0 {
		status = domain.CheckFail
	}
	return domain.CheckResult{
		Name:   "lifecycle",
		Status: status,
		Detail: fmt.Sprintf(
			"未计入覆盖的候选 %d 条：excluded=%d held=%d rejected=%d quarantined=%d",
			blocked, m.ExcludedCount, m.HeldCount, m.RejectedCount, m.QuarantinedCount),
	}
}

func checkReconcile(m domain.CellMetrics, candidates []domain.Candidate) domain.CheckResult {
	recomputed := 0
	for _, cand := range candidates {
		if cand.IsEffective() {
			recomputed++
		}
	}
	if recomputed != m.EffectiveCount {
		return domain.CheckResult{
			Name:   "reconcile",
			Status: domain.CheckFail,
			Detail: fmt.Sprintf("对账失败：逐样本重算 %d 与计数 %d 不一致", recomputed, m.EffectiveCount),
		}
	}
	return domain.CheckResult{
		Name:   "reconcile",
		Status: domain.CheckPass,
		Detail: fmt.Sprintf("逐样本重算有效数 %d 与单元格计数一致", recomputed),
	}
}

func summarize(cells []domain.CellMetrics, allCandidates []domain.Candidate) domain.MatrixTotals {
	t := domain.MatrixTotals{Cells: len(cells)}
	var confWeighted float64
	for _, m := range cells {
		if m.IsGap() {
			t.GapCells++
		}
		if m.Gap == domain.GapChronic {
			t.ChronicGapCells++
		}
		if m.LowConfidence {
			t.LowConfidenceCells++
		}
		if m.Gap == domain.GapEmpty {
			t.EmptyCells++
		}
		t.TotalEffective += m.EffectiveCount
		t.TotalExcluded += m.ExcludedCount
		t.TotalHeld += m.HeldCount
		t.TotalRejected += m.RejectedCount
		t.TotalQuarantined += m.QuarantinedCount
		confWeighted += m.AvgConfidence * float64(m.EffectiveCount)
	}
	t.TotalCandidates = len(allCandidates)
	if t.TotalEffective > 0 {
		t.OverallAvgConf = round2(confWeighted / float64(t.TotalEffective))
	}
	return t
}

// chronicRuns 沿历史快照链统计同一单元格连续缺口轮数（含本轮）。
func (a *Analyzer) chronicRuns(key domain.CellKey, currentGap bool) int {
	if !currentGap {
		return 0
	}
	streak := 1
	for i := len(a.order) - 1; i >= 0; i-- {
		snap := a.history[a.order[i]]
		metrics, ok := findCell(snap, key)
		if !ok || !metrics.IsGap() {
			break
		}
		streak++
	}
	return streak
}

func (a *Analyzer) previousRunID() string {
	if len(a.order) == 0 {
		return ""
	}
	return a.order[len(a.order)-1]
}

func findCell(snap *domain.CoverageSnapshot, key domain.CellKey) (domain.CellMetrics, bool) {
	for _, m := range snap.Cells {
		if m.Cell == key {
			return m, true
		}
	}
	return domain.CellMetrics{}, false
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
