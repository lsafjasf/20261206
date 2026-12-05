package coverage

import (
	"sort"
	"time"

	"covergrid/internal/domain"
)

// BuildPlan 依据快照中的缺口单元格生成下一轮分层采样计划。
// 长期缺口优先、其次风险等级、最后看缺口大小；总量增长不能替代局部补齐。
func BuildPlan(snap *domain.CoverageSnapshot, nextRunID string) *domain.SamplingPlan {
	plan := &domain.SamplingPlan{
		SchemaVersion: domain.SchemaVersion,
		RunID:         snap.RunID,
		NextRunID:     nextRunID,
		GeneratedAt:   time.Now().UTC(),
		Tasks:         []domain.SamplingTask{},
	}

	for _, m := range snap.Cells {
		if !m.IsGap() {
			continue
		}
		requested := m.Deficit
		if requested == 0 {
			// 数量达标但低置信：按配额的四分之一补样以重建置信度。
			requested = max(1, m.Quota/4)
		}
		plan.Tasks = append(plan.Tasks, domain.SamplingTask{
			Cell:             m.Cell,
			Reason:           m.Gap,
			CurrentEffective: m.EffectiveCount,
			Quota:            m.Quota,
			RequestedCount:   requested,
			ChronicRuns:      m.ChronicRuns,
		})
	}

	sort.SliceStable(plan.Tasks, func(i, j int) bool {
		ti, tj := plan.Tasks[i], plan.Tasks[j]
		if ti.ChronicRuns != tj.ChronicRuns {
			return ti.ChronicRuns > tj.ChronicRuns
		}
		if ri, rj := riskRank(ti.Cell.Risk), riskRank(tj.Cell.Risk); ri != rj {
			return ri > rj
		}
		if ti.RequestedCount != tj.RequestedCount {
			return ti.RequestedCount > tj.RequestedCount
		}
		return ti.Cell.String() < tj.Cell.String()
	})
	for i := range plan.Tasks {
		plan.Tasks[i].Priority = i + 1
		plan.TotalToSample += plan.Tasks[i].RequestedCount
	}
	return plan
}

func riskRank(r domain.RiskLevel) int {
	switch r {
	case domain.RiskCritical:
		return 4
	case domain.RiskHigh:
		return 3
	case domain.RiskMedium:
		return 2
	default:
		return 1
	}
}
