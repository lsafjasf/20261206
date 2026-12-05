package runner

import (
	"time"

	"regressionselector/internal/domain"
	"regressionselector/internal/mock"
)

// Runner 驱动选中样本在本地 mock 上执行并生成回传记录。
type Runner struct {
	server  *mock.Server
	samples map[string]domain.Sample
	now     func() time.Time
}

// New 构造 Runner。
func New(server *mock.Server, samples []domain.Sample, now func() time.Time) *Runner {
	index := map[string]domain.Sample{}
	for _, sample := range samples {
		index[sample.ID] = sample
	}
	if now == nil {
		now = time.Now
	}
	return &Runner{server: server, samples: index, now: now}
}

// Execute 按选择结果运行：入选样本执行，跳过样本仅记录 excluded。
func (r *Runner) Execute(token string, change domain.ChangeRequest, selection *domain.SelectionResult) *domain.RunReport {
	report := &domain.RunReport{
		ChangeID:    change.ChangeID,
		Kind:        change.Kind,
		GeneratedAt: r.now().UTC(),
		Selection:   selection,
		TokenUsed:   token,
	}

	selected := map[string]bool{}
	for _, id := range selection.SelectedIDs {
		selected[id] = true
	}
	reasonByID := map[string]domain.SelectionReason{}
	for _, reason := range selection.Reasons {
		reasonByID[reason.SampleID] = reason
	}
	exclusionByID := map[string]domain.Exclusion{}
	for _, exclusion := range selection.Exclusions {
		exclusionByID[exclusion.SampleID] = exclusion
	}

	for _, sample := range r.orderedSamples(selection) {
		reason := reasonByID[sample.ID]
		if !selected[sample.ID] {
			exclusion := exclusionByID[sample.ID]
			record := domain.RunRecord{
				SampleID:  sample.ID,
				Category:  sample.Category,
				Security:  sample.Security,
				Status:    domain.StatusExcluded,
				Ran:       false,
				Skipped:   true,
				Selection: reason,
				Exclusion: &exclusion,
				StartedAt: r.now().UTC(),
			}
			record.FinishedAt = record.StartedAt
			report.Records = append(report.Records, record)
			continue
		}
		report.Records = append(report.Records, r.runOne(token, sample, change, reason))
	}

	for _, record := range report.Records {
		if record.Snapshot != nil {
			report.Snapshots = append(report.Snapshots, *record.Snapshot)
		}
	}
	return report
}

func (r *Runner) orderedSamples(selection *domain.SelectionResult) []domain.Sample {
	ids := append(append([]string{}, selection.SelectedIDs...), selection.SkippedIDs...)
	out := make([]domain.Sample, 0, len(ids))
	for _, id := range ids {
		if sample, ok := r.samples[id]; ok {
			out = append(out, sample)
		}
	}
	return out
}
