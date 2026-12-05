package retrieve

import (
	"sort"
	"strings"

	"regionpolicy/internal/domain"
)

func dateInclusive(value string, date string) (bool, error) {
	target, err := domain.ParseDate(date)
	if err != nil {
		return false, err
	}
	from, err := domain.ParseDate(value)
	if err != nil {
		return false, err
	}
	if target.Before(from) {
		return false, nil
	}
	return true, nil
}

func intervalContains(version domain.Version, date string) (bool, error) {
	ok, err := dateInclusive(version.EffectiveFrom, date)
	if err != nil || !ok {
		return false, err
	}
	if strings.TrimSpace(version.EffectiveTo) == "" {
		return true, nil
	}
	to, err := domain.ParseDate(version.EffectiveTo)
	if err != nil {
		return false, err
	}
	target, err := domain.ParseDate(date)
	if err != nil {
		return false, err
	}
	return !target.After(to), nil
}

func BuildRelationIndex(policy *domain.Policy) map[string]string {
	successor := make(map[string]string, len(policy.Versions))
	for i := range policy.Versions {
		version := &policy.Versions[i]
		if version.SupersededBy != "" {
			successor[version.ID] = version.SupersededBy
		}
		if version.Supersedes != "" {
			successor[version.Supersedes] = version.ID
		}
	}
	return successor
}

func versionRef(policy *domain.Policy, id string) *domain.VersionRef {
	version, ok := policy.FindVersion(id)
	if !ok {
		return nil
	}
	return &domain.VersionRef{
		ID:            version.ID,
		Version:       version.Version,
		Title:         version.Title,
		Region:        version.Region,
		EffectiveFrom: version.EffectiveFrom,
	}
}

func ResolveScopes(policy *domain.Policy, date string) ([]domain.ScopeView, error) {
	if _, err := domain.ParseDate(date); err != nil {
		return nil, err
	}
	successor := BuildRelationIndex(policy)
	views := make([]domain.ScopeView, 0, len(policy.Versions))
	for i := range policy.Versions {
		version := policy.Versions[i]
		counts := make(map[string]int)
		for _, clause := range version.Clauses {
			status := clause.ProcessingStatus
			if status == "" {
				status = domain.StatusVerified
			}
			counts[status]++
		}

		view := domain.ScopeView{
			PolicyID:         policy.ID,
			VersionID:        version.ID,
			Version:          version.Version,
			Region:           version.Region,
			RegionName:       policy.RegionName(version.Region),
			Title:            version.Title,
			EffectiveFrom:    version.EffectiveFrom,
			EffectiveTo:      version.EffectiveTo,
			Date:             date,
			ClauseCount:      len(version.Clauses),
			ProcessingCounts: counts,
		}
		if ref := versionRef(policy, version.Supersedes); ref != nil {
			view.Supersedes = ref
		}
		if ref := versionRef(policy, version.SupersededBy); ref != nil {
			view.SupersededBy = ref
		}

		from, _ := domain.ParseDate(version.EffectiveFrom)
		target, _ := domain.ParseDate(date)
		switch {
		case target.Before(from):
			view.State = domain.ScopeUpcoming
			view.Applicable = false
			view.Reason = "生效期自 " + version.EffectiveFrom + " 起，查询日尚未生效"
			views = append(views, view)
			continue
		case version.EffectiveTo != "":
			to, err := domain.ParseDate(version.EffectiveTo)
			if err != nil {
				return nil, err
			}
			if target.After(to) {
				view.State = domain.ScopeExpired
				view.Applicable = false
				view.Reason = "生效期已于 " + version.EffectiveTo + " 结束"
				views = append(views, view)
				continue
			}
		}

		if nextID := successor[version.ID]; nextID != "" {
			if next, ok := policy.FindVersion(nextID); ok && next.Region == version.Region {
				nextFrom, err := domain.ParseDate(next.EffectiveFrom)
				if err != nil {
					return nil, err
				}
				if !target.Before(nextFrom) {
					view.State = domain.ScopeSuperseded
					view.Applicable = false
					view.SupersededBy = versionRef(policy, nextID)
					view.Reason = "已被 " + next.Version + "（" + next.ID + "，自 " + next.EffectiveFrom + " 生效）替代"
					views = append(views, view)
					continue
				}
			}
		}

		view.State = domain.ScopeCurrent
		view.Applicable = true
		view.Reason = "查询日处于生效期且无生效中的替代"
		views = append(views, view)
	}

	sort.SliceStable(views, func(i, j int) bool {
		if views[i].Region != views[j].Region {
			return views[i].Region < views[j].Region
		}
		if views[i].EffectiveFrom != views[j].EffectiveFrom {
			return views[i].EffectiveFrom < views[j].EffectiveFrom
		}
		return views[i].VersionID < views[j].VersionID
	})
	return views, nil
}

func AttachConflictIDs(views []domain.ScopeView, conflicts []domain.Conflict) []domain.ScopeView {
	byVersion := make(map[string][]string)
	for _, conflict := range conflicts {
		for _, versionID := range conflict.VersionIDs {
			byVersion[versionID] = append(byVersion[versionID], conflict.ID)
		}
	}
	for i := range views {
		ids := byVersion[views[i].VersionID]
		if len(ids) == 0 {
			continue
		}
		sort.Strings(ids)
		views[i].ConflictIDs = dedupStrings(ids)
	}
	return views
}

func ApplicableViews(views []domain.ScopeView, region string) []domain.ScopeView {
	result := make([]domain.ScopeView, 0)
	for _, view := range views {
		if view.Region == region && view.Applicable {
			result = append(result, view)
		}
	}
	return result
}

func dedupStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func NormalizeRegions(policy *domain.Policy, explicit []string, singular string) ([]string, error) {
	raw := make([]string, 0, len(explicit)+1)
	if strings.TrimSpace(singular) != "" {
		raw = append(raw, singular)
	}
	raw = append(raw, explicit...)
	seen := make(map[string]struct{})
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		code := strings.ToUpper(strings.TrimSpace(item))
		if code == "" {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		known := false
		for _, region := range policy.Regions {
			if strings.EqualFold(region.Code, code) {
				code = region.Code
				known = true
				break
			}
		}
		if !known {
			for _, version := range policy.Versions {
				if strings.EqualFold(version.Region, code) {
					code = version.Region
					known = true
					break
				}
			}
		}
		if !known {
			return nil, domain.NewValidationError("未知地区代码 %q；可选：%s", code, strings.Join(regionCodes(policy), ", "))
		}
		seen[code] = struct{}{}
		result = append(result, code)
	}
	if len(result) == 0 {
		for _, region := range policy.Regions {
			result = append(result, region.Code)
		}
	}
	return result, nil
}

func regionCodes(policy *domain.Policy) []string {
	result := make([]string, 0, len(policy.Regions))
	for _, region := range policy.Regions {
		result = append(result, region.Code)
	}
	return result
}
