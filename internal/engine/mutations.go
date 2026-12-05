package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"regionpolicy/internal/domain"
)

func normalizeIncomingVersion(policy *domain.Policy, version *domain.Version) {
	version.ID = strings.TrimSpace(version.ID)
	version.PolicyID = policy.ID
	version.Version = strings.TrimSpace(version.Version)
	version.Region = strings.ToUpper(strings.TrimSpace(version.Region))
	version.RegionName = strings.TrimSpace(version.RegionName)
	if version.RegionName == "" {
		version.RegionName = policy.RegionName(version.Region)
	}
	version.Title = strings.TrimSpace(version.Title)
	version.EffectiveFrom = strings.TrimSpace(version.EffectiveFrom)
	version.EffectiveTo = strings.TrimSpace(version.EffectiveTo)
	version.Supersedes = strings.TrimSpace(version.Supersedes)
	version.SupersededBy = strings.TrimSpace(version.SupersededBy)
	if version.RecordStatus == "" {
		version.RecordStatus = domain.RecordStatusActive
	}
	if version.ProcessingStatus == "" {
		version.ProcessingStatus = domain.StatusVerified
	}
	for i := range version.Clauses {
		clause := &version.Clauses[i]
		clause.ID = strings.TrimSpace(clause.ID)
		clause.Key = strings.TrimSpace(clause.Key)
		clause.Title = strings.TrimSpace(clause.Title)
		clause.Text = strings.TrimSpace(clause.Text)
		if clause.ProcessingStatus == "" {
			clause.ProcessingStatus = domain.StatusVerified
		}
		if clause.Source.Article == "" {
			clause.Source.Article = clause.Article
		}
	}
}

func validateIncomingVersion(policy *domain.Policy, version domain.Version) error {
	if version.ID == "" {
		return domain.NewValidationError("新版本缺少 id")
	}
	if _, exists := policy.FindVersion(version.ID); exists {
		return domain.NewValidationError("版本 ID 已存在: %s", version.ID)
	}
	knownRegion := false
	for _, region := range policy.Regions {
		if region.Code == version.Region {
			knownRegion = true
			break
		}
	}
	if !knownRegion {
		return domain.NewValidationError("未知地区代码: %s", version.Region)
	}
	if version.Title == "" {
		return domain.NewValidationError("版本 %s 缺少标题", version.ID)
	}
	if _, err := domain.ParseDate(version.EffectiveFrom); err != nil {
		return domain.NewValidationError("版本 %s 生效日期无效: %v", version.ID, err)
	}
	if version.EffectiveTo != "" {
		to, err := domain.ParseDate(version.EffectiveTo)
		if err != nil {
			return domain.NewValidationError("版本 %s 失效日期无效: %v", version.ID, err)
		}
		from, _ := domain.ParseDate(version.EffectiveFrom)
		if to.Before(from) {
			return domain.NewValidationError("版本 %s 生效区间倒置", version.ID)
		}
	}
	if len(version.Clauses) == 0 {
		return domain.NewValidationError("版本 %s 至少包含一条条款", version.ID)
	}
	clauseIDs := make(map[string]struct{})
	for _, clause := range version.Clauses {
		if clause.ID == "" || clause.Key == "" || clause.Text == "" {
			return domain.NewValidationError("版本 %s 的条款缺少 id/key/text", version.ID)
		}
		if _, exists := clauseIDs[clause.ID]; exists {
			return domain.NewValidationError("新版本条款 ID 重复: %s", clause.ID)
		}
		clauseIDs[clause.ID] = struct{}{}
	}
	if version.Supersedes != "" {
		old, ok := policy.FindVersion(version.Supersedes)
		if !ok {
			return domain.NewValidationError("替代目标版本不存在: %s", version.Supersedes)
		}
		if old.Region != version.Region {
			return domain.NewValidationError("不能用 %s 地区版本替代 %s 地区版本", version.Region, old.Region)
		}
	}
	if version.SupersededBy != "" {
		if _, ok := policy.FindVersion(version.SupersededBy); !ok {
			return domain.NewValidationError("supersededBy 指向不存在版本: %s", version.SupersededBy)
		}
	}
	return nil
}

func (e *Engine) AddVersion(policyID string, incoming domain.Version) (*AddVersionResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if policyID != "" && policyID != e.policy.ID {
		return nil, domain.NewNotFoundError("制度", policyID)
	}
	normalizeIncomingVersion(e.policy, &incoming)
	if err := validateIncomingVersion(e.policy, incoming); err != nil {
		return nil, err
	}

	beforeConflicts := make(map[string]struct{}, len(e.conflicts))
	for _, item := range e.conflicts {
		beforeConflicts[item.ID] = struct{}{}
	}
	oldVersionID := incoming.Supersedes
	e.policy.Versions = append(e.policy.Versions, incoming)
	if oldVersionID != "" {
		for i := range e.policy.Versions {
			if e.policy.Versions[i].ID == oldVersionID {
				e.policy.Versions[i].SupersededBy = incoming.ID
				break
			}
		}
	}
	if err := e.store.SavePolicyState(*e.policy); err != nil {
		return nil, fmtErrorWrap(err, "持久化政策状态失败")
	}

	e.refreshConflictsLocked(nil)
	if err := e.archiveConflictsLocked(); err != nil {
		return nil, err
	}
	newConflicts := make([]domain.Conflict, 0)
	for _, item := range e.conflicts {
		if _, existed := beforeConflicts[item.ID]; !existed {
			newConflicts = append(newConflicts, item)
		}
	}

	invalidatedIDs, err := e.markInvalidationsLocked(incoming)
	if err != nil {
		return nil, err
	}
	added := e.policy.Versions[len(e.policy.Versions)-1]
	return &AddVersionResult{
		Version:                added,
		SupersededVersionID:    oldVersionID,
		Conflicts:              newConflicts,
		InvalidatedSnapshotIDs: invalidatedIDs,
		Warnings:               collectVersionWarnings(added),
	}, nil
}

func collectVersionWarnings(version domain.Version) []string {
	warnings := make([]string, 0)
	for _, clause := range version.Clauses {
		if clause.ProcessingStatus == domain.StatusPendingReview {
			warnings = append(warnings, "条款 "+clause.ID+" 为 pending_review，引用前需复核来源")
		}
	}
	sort.Strings(warnings)
	return warnings
}

func (e *Engine) markInvalidationsLocked(newVersion domain.Version) ([]string, error) {
	if newVersion.Supersedes == "" {
		return []string{}, nil
	}
	metas, err := e.store.ListSnapshotMetas()
	if err != nil {
		return nil, err
	}
	oldVersion, _ := e.policy.FindVersion(newVersion.Supersedes)
	region := ""
	if oldVersion != nil {
		region = oldVersion.Region
	}
	invalidated := make([]string, 0)
	for _, meta := range metas {
		if !containsString(meta.MatchedVersionIDs, newVersion.Supersedes) {
			continue
		}
		snapshot, err := e.store.LoadSnapshot(meta.ID)
		if err != nil {
			return nil, err
		}
		e.recheckSnapshotLocked(snapshot)
		if snapshot.Validity != domain.ValidityInvalidated {
			continue
		}
		if err := e.store.SaveSnapshot(snapshot); err != nil {
			return nil, err
		}
		reason := "旧版本 " + newVersion.Supersedes + " 被 " + newVersion.Version + "（" + newVersion.ID +
			"，自 " + newVersion.EffectiveFrom + " 生效）替代，快照 " + snapshot.ID + " 的答案失效"
		if snapshot.Recheck != nil && len(snapshot.Recheck.Details) > 0 {
			reason = snapshot.Recheck.Details[0]
		}
		record := domain.Invalidation{
			ID:           fmt.Sprintf("inv-%s-%s", newVersion.ID, snapshot.ID),
			At:           e.Clock().UTC().Format(time.RFC3339),
			SnapshotID:   snapshot.ID,
			PolicyID:     e.policy.ID,
			Region:       region,
			OldVersionID: newVersion.Supersedes,
			NewVersionID: newVersion.ID,
			Reason:       reason,
		}
		if err := e.store.SaveInvalidation(record); err != nil {
			return nil, err
		}
		invalidated = append(invalidated, snapshot.ID)
	}
	sort.Strings(invalidated)
	return invalidated, nil
}
