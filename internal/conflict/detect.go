package conflict

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"regionpolicy/internal/domain"
)

const farFuture = "9999-12-31"

func Detect(policy *domain.Policy, detectedAt time.Time) []domain.Conflict {
	conflicts := make([]domain.Conflict, 0)
	versions := append([]domain.Version(nil), policy.Versions...)
	sort.SliceStable(versions, func(i, j int) bool {
		if versions[i].Region != versions[j].Region {
			return versions[i].Region < versions[j].Region
		}
		if versions[i].EffectiveFrom != versions[j].EffectiveFrom {
			return versions[i].EffectiveFrom < versions[j].EffectiveFrom
		}
		return versions[i].ID < versions[j].ID
	})

	for i := 0; i < len(versions); i++ {
		for j := i + 1; j < len(versions); j++ {
			left := versions[i]
			right := versions[j]
			if left.Region != right.Region || linked(left, right) || !intervalsOverlap(left, right) {
				continue
			}
			regionName := policy.RegionName(left.Region)
			conflicts = append(conflicts, overlappingConflict(policy, left, right, regionName, detectedAt))
			conflicts = append(conflicts, mismatchConflicts(policy, left, right, regionName, detectedAt)...)
		}
	}
	sort.SliceStable(conflicts, func(i, j int) bool { return conflicts[i].ID < conflicts[j].ID })
	return conflicts
}

func linked(left, right domain.Version) bool {
	return left.ID == left.Supersedes || left.ID == right.Supersedes ||
		right.ID == left.SupersededBy || left.ID == right.SupersededBy ||
		left.SupersededBy == right.ID || right.SupersededBy == left.ID
}

func intervalEnd(version domain.Version) (time.Time, error) {
	if strings.TrimSpace(version.EffectiveTo) == "" {
		return domain.ParseDate(farFuture)
	}
	return domain.ParseDate(version.EffectiveTo)
}

func intervalsOverlap(left, right domain.Version) bool {
	leftStart, err := domain.ParseDate(left.EffectiveFrom)
	if err != nil {
		return false
	}
	rightStart, err := domain.ParseDate(right.EffectiveFrom)
	if err != nil {
		return false
	}
	leftEnd, err := intervalEnd(left)
	if err != nil {
		return false
	}
	rightEnd, err := intervalEnd(right)
	if err != nil {
		return false
	}
	return !leftStart.After(rightEnd) && !rightStart.After(leftEnd)
}

func pairSuffix(left, right domain.Version) string {
	if left.ID <= right.ID {
		return left.ID + "__" + right.ID
	}
	return right.ID + "__" + left.ID
}

func orderedPair(left, right domain.Version) (domain.Version, domain.Version) {
	if left.ID <= right.ID {
		return left, right
	}
	return right, left
}

func sources(left, right domain.Version) []domain.Source {
	return []domain.Source{left.Source, right.Source}
}

func overlappingConflict(policy *domain.Policy, left, right domain.Version, regionName string, at time.Time) domain.Conflict {
	left, right = orderedPair(left, right)
	id := fmt.Sprintf("CF-%s-OVERLAP-%s", policy.ID, pairSuffix(left, right))
	summary := fmt.Sprintf("版本 %s（%s，%s 起）与 %s（%s，%s 起）在 %s 生效期重叠且无替代链接，同一日期可能命中两套条款，检索不得混用。",
		left.Version, left.ID, left.EffectiveFrom, right.Version, right.ID, right.EffectiveFrom, regionName)
	return domain.Conflict{
		ID:         id,
		Type:       domain.ConflictOverlap,
		PolicyID:   policy.ID,
		PolicyName: policy.Name,
		Region:     left.Region,
		RegionName: regionName,
		Title:      fmt.Sprintf("%s 存在两个未建立替代关系的重叠版本", regionName),
		Summary:    summary,
		Status:     domain.ConflictOpen,
		DetectedAt: at.UTC(),
		VersionIDs: []string{left.ID, right.ID},
		Sources:    sources(left, right),
		Details: []domain.ConflictDetail{{
			Message: fmt.Sprintf("重叠区间内两版本同时可适用：%s vs %s", left.Version, right.Version),
		}},
	}
}

func clauseByKey(version domain.Version, key string) (domain.Clause, bool) {
	for _, clause := range version.Clauses {
		if clause.Key == key {
			return clause, true
		}
	}
	return domain.Clause{}, false
}

func clauseValue(clause domain.Clause) string {
	if clause.Metric != nil && strings.TrimSpace(clause.Metric.Value) != "" {
		return normalizeValue(clause.Metric.Value + clause.Metric.Unit)
	}
	return normalizeValue(clause.Text)
}

func normalizeValue(value string) string {
	value = strings.TrimSpace(value)
	replacer := strings.NewReplacer(" ", "", "　", "", "，", ",", "。", ".", "％", "%")
	return replacer.Replace(value)
}

func mismatchConflicts(policy *domain.Policy, left, right domain.Version, regionName string, at time.Time) []domain.Conflict {
	left, right = orderedPair(left, right)
	rightKeys := make(map[string]domain.Clause)
	for _, clause := range right.Clauses {
		rightKeys[clause.Key] = clause
	}
	result := make([]domain.Conflict, 0)
	seen := make(map[string]bool)
	for _, leftClause := range left.Clauses {
		rightClause, ok := rightKeys[leftClause.Key]
		if !ok || seen[leftClause.Key] {
			continue
		}
		seen[leftClause.Key] = true
		leftValue := clauseValue(leftClause)
		rightValue := clauseValue(rightClause)
		if leftValue == "" || rightValue == "" || leftValue == rightValue {
			continue
		}
		label := leftClause.Title
		if leftClause.Metric != nil && leftClause.Metric.Label != "" {
			label = leftClause.Metric.Label
		}
		id := fmt.Sprintf("CF-%s-MISMATCH-%s__%s", policy.ID, leftClause.Key, pairSuffix(left, right))
		summary := fmt.Sprintf("同一参数键 %s 在重叠版本 %s 与 %s 中取值不同：%s（%s） vs %s（%s），两侧条款来源均已归档，回答必须标注冲突且不得择一混用。",
			leftClause.Key, left.Version, right.Version,
			displayValue(leftClause), leftClause.ID, displayValue(rightClause), rightClause.ID)
		result = append(result, domain.Conflict{
			ID:          id,
			Type:        domain.ConflictValueMismatch,
			PolicyID:    policy.ID,
			PolicyName:  policy.Name,
			Region:      left.Region,
			RegionName:  regionName,
			Title:       fmt.Sprintf("%s 维度“%s”两版取值不一致", regionName, label),
			Summary:     summary,
			Status:      domain.ConflictOpen,
			DetectedAt:  at.UTC(),
			VersionIDs:  []string{left.ID, right.ID},
			EvidenceIDs: []string{leftClause.ID, rightClause.ID},
			Sources:     sources(left, right),
			Details: []domain.ConflictDetail{{
				Message:         fmt.Sprintf("维度 %s 取值分歧", leftClause.Key),
				ClauseKey:       leftClause.Key,
				LeftEvidenceID:  leftClause.ID,
				RightEvidenceID: rightClause.ID,
				LeftValue:       displayValue(leftClause),
				RightValue:      displayValue(rightClause),
			}},
		})
	}
	return result
}

func displayValue(clause domain.Clause) string {
	if clause.Metric != nil && clause.Metric.Value != "" {
		return clause.Metric.Value + clause.Metric.Unit
	}
	return clause.Text
}

func ApplyResolution(target *domain.Conflict, resolution string, at time.Time) {
	target.Status = domain.ConflictResolved
	target.Resolution = strings.TrimSpace(resolution)
	resolvedAt := at.UTC()
	target.ResolvedAt = &resolvedAt
}

func ByID(conflicts []domain.Conflict, id string) (*domain.Conflict, bool) {
	for i := range conflicts {
		if conflicts[i].ID == id {
			return &conflicts[i], true
		}
	}
	return nil, false
}
