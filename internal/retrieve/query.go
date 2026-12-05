package retrieve

import (
	"fmt"
	"strings"
	"time"

	"regionpolicy/internal/domain"
)

const CrossRegionMarker = "跨区问题不可直接比较：同一制度在不同地区使用不同版本，条款与参数不得混用"

type Request struct {
	PolicyID string   `json:"policyId"`
	Question string   `json:"question"`
	Region   string   `json:"region,omitempty"`
	Regions  []string `json:"regions,omitempty"`
	Date     string   `json:"date"`
	Limit    int      `json:"limit,omitempty"`
}

type RegionResult struct {
	Panel    domain.RegionPanel `json:"panel"`
	Evidence []domain.Evidence  `json:"evidence"`
	Warnings []string           `json:"warnings"`
}

func Today(now time.Time) string { return now.Format(domain.DateLayout) }

func BuildPanel(policy *domain.Policy, allViews []domain.ScopeView, request Request, region string, now time.Time) (domain.RegionPanel, []domain.Evidence, []string, error) {
	date := request.Date
	regionViews := make([]domain.ScopeView, 0)
	for _, view := range allViews {
		if view.Region == region {
			regionViews = append(regionViews, view)
		}
	}
	applicable := ApplicableViews(allViews, region)
	limit := request.Limit
	if limit == 0 {
		limit = 20
	}
	evidences := Search(policy, applicable, request.Question, limit)
	dimensions := BuildDimensions(policy, applicable)
	warnings := PendingWarnings(evidences)
	warnings = append(warnings, historicalReplacementWarnings(policy, applicable, date, now)...)

	answer := ComposeAnswer(applicable, evidences)
	panel := domain.RegionPanel{
		Region:         region,
		RegionName:     policy.RegionName(region),
		Status:         domain.SnapshotAnswered,
		Answer:         answer,
		AnswerValidity: domain.ValidityValid,
		Scopes:         regionViews,
		Evidence:       evidences,
		Dimensions:     dimensions,
		Warnings:       dedupStrings(warnings),
		FilterTrace:    buildTrace(policy, region, date, regionViews, applicable, evidences),
	}
	if len(applicable) > 0 {
		primary := applicable[0]
		panel.Scope = &primary
	} else {
		panel.Status = domain.SnapshotFailed
		panel.AnswerValidity = "unavailable"
		panel.Answer = "该地区在查询日期没有适用版本；请检查日期或替代关系。"
	}
	return panel, evidences, panel.Warnings, nil
}

func buildTrace(policy *domain.Policy, region, date string, regionViews, applicable []domain.ScopeView, evidences []domain.Evidence) domain.FilterTrace {
	trace := domain.FilterTrace{
		Date:                 date,
		Region:               region,
		VersionCount:         len(policy.Versions),
		ApplicableVersionIDs: make([]string, 0, len(applicable)),
		ReturnedClauses:      len(evidences),
	}
	regionVersionCount := 0
	for _, version := range policy.Versions {
		if version.Region == region {
			regionVersionCount++
			for _, clause := range version.Clauses {
				if excludedClauseStatuses[clause.ProcessingStatus] {
					trace.ExcludedByProcessingStatus++
				}
			}
		}
	}
	trace.ExcludedByRegion = len(policy.Versions) - regionVersionCount
	for _, view := range regionViews {
		switch view.State {
		case domain.ScopeExpired, domain.ScopeUpcoming:
			trace.ExcludedByEffectivePeriod++
		case domain.ScopeSuperseded:
			trace.ExcludedBySupersession++
		}
	}
	for _, view := range applicable {
		trace.ApplicableVersionIDs = append(trace.ApplicableVersionIDs, view.VersionID)
	}
	return trace
}

func historicalReplacementWarnings(policy *domain.Policy, applicable []domain.ScopeView, date string, now time.Time) []string {
	queryDate, err := domain.ParseDate(date)
	if err != nil {
		return nil
	}
	today, err := domain.ParseDate(Today(now))
	if err != nil {
		today = now.UTC()
	}
	successor := BuildRelationIndex(policy)
	warnings := make([]string, 0)
	for _, view := range applicable {
		nextID := successor[view.VersionID]
		if nextID == "" {
			continue
		}
		next, ok := policy.FindVersion(nextID)
		if !ok || next.Region != view.Region {
			continue
		}
		nextFrom, err := domain.ParseDate(next.EffectiveFrom)
		if err != nil {
			continue
		}
		if nextFrom.After(queryDate) && !nextFrom.After(today) {
			warnings = append(warnings, fmt.Sprintf(
				"查询日 %s 适用版本 %s（%s）如今已被 %s（%s，自 %s 生效）替代；本答案是该日期的时点答案，按当前政策已失效，请勿当作现行依据。",
				date, view.Version, view.VersionID, next.Version, next.ID, next.EffectiveFrom,
			))
		}
	}
	sortStrings(warnings)
	return warnings
}

func ComposeAnswer(scopes []domain.ScopeView, evidences []domain.Evidence) string {
	if len(scopes) == 0 || len(evidences) == 0 {
		return "未在指定地区、日期与替代关系下检索到可引用的有效条款；请调整问题、地区或生效日期。"
	}
	byVersion := make(map[string][]domain.Evidence)
	for _, evidence := range evidences {
		byVersion[evidence.VersionID] = append(byVersion[evidence.VersionID], evidence)
	}
	var builder strings.Builder
	for _, scope := range scopes {
		group := byVersion[scope.VersionID]
		if len(group) == 0 {
			continue
		}
		period := "生效期 " + scope.EffectiveFrom + " 起"
		if scope.EffectiveTo != "" {
			period = "生效期 " + scope.EffectiveFrom + " 至 " + scope.EffectiveTo
		}
		fmt.Fprintf(&builder, "【%s｜%s %s 版本｜%s】", scope.RegionName, scope.Region, scope.Version, period)
		for _, evidence := range group {
			text := CleanClauseText(evidence.Text)
			fmt.Fprintf(&builder, "%s《%s》（%s，来源：%s）", evidence.Article, evidence.Title, text, Citation(evidence))
		}
	}
	return builder.String()
}

func BuildComparison(policy *domain.Policy, date string, regions []string, panels []domain.RegionPanel) *domain.Comparison {
	comparison := &domain.Comparison{
		CrossRegion: len(dedupStrings(regions)) > 1,
		Comparable:  false,
		Marker:      CrossRegionMarker,
		RegionCodes: append([]string(nil), regions...),
		Dimensions:  make([]domain.ComparisonDimension, 0),
	}
	reasons := make([]string, 0, len(panels))
	order := make([]string, 0)
	labels := make(map[string]string)
	valuesByKey := make(map[string][]domain.Dimension)
	for _, panel := range panels {
		if panel.Scope != nil {
			reasons = append(reasons, fmt.Sprintf("%s（%s）适用 %s 版本 %s，生效自 %s",
				panel.RegionName, panel.Region, panel.Scope.Version, panel.Scope.VersionID, panel.Scope.EffectiveFrom))
		} else {
			reasons = append(reasons, fmt.Sprintf("%s（%s）在 %s 无适用版本", panel.RegionName, panel.Region, date))
		}
		for _, dimension := range panel.Dimensions {
			if _, ok := labels[dimension.Key]; !ok {
				order = append(order, dimension.Key)
				labels[dimension.Key] = dimension.Label
			}
			if labels[dimension.Key] == "" {
				labels[dimension.Key] = dimension.Label
			}
			valuesByKey[dimension.Key] = append(valuesByKey[dimension.Key], dimension)
		}
	}
	comparison.Reason = "跨区检索涉及：" + strings.Join(reasons, "；") +
		"。各地区版本独立维护替代链与生效期，条款文本、参数与来源互不通用。"
	for _, key := range order {
		values := valuesByKey[key]
		different := false
		first := ""
		for _, value := range values {
			normalized := strings.TrimSpace(value.Value + value.Unit)
			if first == "" {
				first = normalized
			} else if normalized != first {
				different = true
			}
		}
		note := "数值碰巧一致，但版本、生效期与来源不同，仍不可直接比较或混用条款。"
		if different {
			note = "各地区取值不同，源自各自有效版本，反映政策差异而非可换算的优劣。"
		}
		comparison.Dimensions = append(comparison.Dimensions, domain.ComparisonDimension{
			Key: key, Label: labels[key], Different: different, Values: values, Note: note,
		})
	}
	return comparison
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j-1] > values[j]; j-- {
			values[j-1], values[j] = values[j], values[j-1]
		}
	}
}
