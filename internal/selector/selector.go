package selector

import (
	"sort"
	"time"

	"regressionselector/internal/domain"
)

// HistoryWindow 是历史失败被视为“近期”的时间窗口。
const HistoryWindow = 30 * 24 * time.Hour

// Selector 基于变更字段、近期历史失败和依赖图选择回归子集。
type Selector struct {
	samples []domain.Sample
	graph   *GraphIndex
	history map[string][]domain.HistoryFailure
	now     time.Time
}

// New 构造选择器。now 用于历史窗口判定，保证结果可复现。
func New(samples []domain.Sample, graph *domain.Graph, history []domain.HistoryFailure, now time.Time) *Selector {
	hist := map[string][]domain.HistoryFailure{}
	for _, fail := range history {
		hist[fail.SampleID] = append(hist[fail.SampleID], fail)
	}
	return &Selector{
		samples: samples,
		graph:   NewGraphIndex(graph),
		history: hist,
		now:     now,
	}
}

func intersectFields(sampleFields, changed []string) []string {
	set := map[string]bool{}
	for _, field := range changed {
		set[field] = true
	}
	var matched []string
	for _, field := range sampleFields {
		if set[field] {
			matched = append(matched, field)
		}
	}
	sort.Strings(matched)
	return matched
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// Select 执行选择并返回带原因证据的完整结果。
func (s *Selector) Select(req domain.ChangeRequest) *domain.SelectionResult {
	impact := s.graph.Impact(req.Components)
	excludedSet := map[string]bool{}
	for _, id := range req.ExcludeSampleIDs {
		excludedSet[id] = true
	}

	result := &domain.SelectionResult{ChangeID: req.ChangeID}
	for _, sample := range s.samples {
		result.TotalSamples++
		if sample.Security {
			result.SecurityTotal++
		}

		reason := domain.SelectionReason{SampleID: sample.ID, Security: sample.Security}
		var reasons []domain.ReasonCode

		if sample.Security {
			reasons = append(reasons, domain.ReasonSecurityMandatory)
		}
		if matched := intersectFields(sample.Fields, req.ChangedFields); len(matched) > 0 {
			reasons = append(reasons, domain.ReasonChangedField)
			reason.MatchedFields = matched
		}
		if path, ok := impact[sample.Component]; ok && len(path) > 0 {
			reasons = append(reasons, domain.ReasonDependencyGraph)
			reason.ImpactedVia = path
		}
		var evidence []string
		for _, fail := range s.history[sample.ID] {
			if s.now.Sub(fail.At) <= HistoryWindow {
				evidence = append(evidence, fail.At.UTC().Format(time.RFC3339)+" "+fail.Detail)
			}
		}
		if len(evidence) > 0 {
			reasons = append(reasons, domain.ReasonHistoryFailure)
			sort.Strings(evidence)
			reason.HistoryEvidence = evidence
		}

		// 安全样本强制全量：即使被请求跳过也保留，并记录拒绝证据。
		if sample.Security && excludedSet[sample.ID] {
			result.RejectedSecurityExclusions = append(
				result.RejectedSecurityExclusions, sample.ID)
			excludedSet[sample.ID] = false
		}

		if len(reasons) > 0 && !excludedSet[sample.ID] {
			reason.Selected = true
			reason.Reasons = dedupeReasons(reasons)
			result.SelectedIDs = append(result.SelectedIDs, sample.ID)
			result.SelectedCount++
		} else if excludedSet[sample.ID] {
			result.SkippedIDs = append(result.SkippedIDs, sample.ID)
			result.SkippedCount++
			result.Exclusions = append(result.Exclusions, domain.Exclusion{
				SampleID:  sample.ID,
				Reason:    "requested_exclusion_no_selection_signal",
				Requested: true,
				Security:  sample.Security,
			})
		} else {
			result.SkippedIDs = append(result.SkippedIDs, sample.ID)
			result.SkippedCount++
			result.Exclusions = append(result.Exclusions, domain.Exclusion{
				SampleID:  sample.ID,
				Reason:    "no_changed_field_graph_or_history_signal",
				Requested: false,
				Security:  sample.Security,
			})
		}
		result.Reasons = append(result.Reasons, reason)
	}

	sort.Strings(result.SelectedIDs)
	sort.Strings(result.SkippedIDs)
	sort.Strings(result.RejectedSecurityExclusions)
	sort.Slice(result.Reasons, func(i, j int) bool { return result.Reasons[i].SampleID < result.Reasons[j].SampleID })
	sort.Slice(result.Exclusions, func(i, j int) bool { return result.Exclusions[i].SampleID < result.Exclusions[j].SampleID })
	return result
}

func dedupeReasons(in []domain.ReasonCode) []domain.ReasonCode {
	seen := map[domain.ReasonCode]bool{}
	var out []domain.ReasonCode
	for _, code := range in {
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}
