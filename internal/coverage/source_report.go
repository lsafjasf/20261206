package coverage

import (
	"fmt"
	"sort"
	"time"

	"covergrid/internal/domain"
)

// BuildSourceReport 按来源 URI 汇总候选样本数量、有效数与平均置信度，
// 并附加每条来源的校验记录。
func BuildSourceReport(run domain.Run) *domain.SourceReport {
	type agg struct {
		info    domain.SourceInfo
		confSum float64
	}
	byURI := map[string]*agg{}
	for _, cand := range run.Candidates {
		a, ok := byURI[cand.Source]
		if !ok {
			a = &agg{info: domain.SourceInfo{
				URI:      cand.Source,
				Kind:     "local-mock",
				Checksum: cand.SourceChecksum,
			}}
			byURI[cand.Source] = a
		}
		a.info.Candidates++
		if cand.IsEffective() {
			a.info.Effective++
			a.confSum += cand.Confidence
		}
	}

	report := &domain.SourceReport{
		SchemaVersion: domain.SchemaVersion,
		RunID:         run.RunID,
		GeneratedAt:   time.Now().UTC(),
		Sources:       []domain.SourceInfo{},
		Checks:        []domain.CheckResult{},
	}
	for _, a := range byURI {
		if a.info.Effective > 0 {
			a.info.AvgConf = round2(a.confSum / float64(a.info.Effective))
		}
		report.Sources = append(report.Sources, a.info)
	}
	sort.Slice(report.Sources, func(i, j int) bool {
		return report.Sources[i].URI < report.Sources[j].URI
	})

	for _, src := range report.Sources {
		status := domain.CheckPass
		detail := fmt.Sprintf("来源 %s 校验通过：%d 条候选，%d 条有效", src.URI, src.Candidates, src.Effective)
		if src.Effective == 0 {
			status = domain.CheckWarn
			detail = fmt.Sprintf("来源 %s 没有任何有效样本（%d 条候选均未计入覆盖）", src.URI, src.Candidates)
		}
		if src.Checksum == "" {
			status = domain.CheckFail
			detail = fmt.Sprintf("来源 %s 缺少校验和", src.URI)
		}
		report.Checks = append(report.Checks, domain.CheckResult{
			Name:   "source:" + src.URI,
			Status: status,
			Detail: detail,
		})
	}
	return report
}
