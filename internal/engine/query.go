package engine

import (
	"fmt"
	"sort"
	"strings"

	"regionpolicy/internal/domain"
	"regionpolicy/internal/retrieve"
)

func (e *Engine) buildSnapshot(request QueryRequest, forceCompare bool) (*domain.Snapshot, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if request.PolicyID != "" && request.PolicyID != e.policy.ID {
		return nil, domain.NewNotFoundError("制度", request.PolicyID)
	}
	request.PolicyID = e.policy.ID
	date := strings.TrimSpace(request.Date)
	if date == "" {
		date = e.Clock().Format(domain.DateLayout)
		request.Date = date
	}
	regions, err := retrieve.NormalizeRegions(e.policy, request.Regions, request.Region)
	if err != nil {
		return nil, err
	}
	if forceCompare && len(regions) < 2 {
		return nil, domain.NewValidationError("跨区比较至少需要两个地区，例如 CN-SH,CN-SZ")
	}

	views, err := retrieve.ResolveScopes(e.policy, date)
	if err != nil {
		return nil, err
	}
	views = retrieve.AttachConflictIDs(views, e.conflicts)
	now := e.Clock()
	snapshot := &domain.Snapshot{
		ID:                newSnapshotID(now),
		CreatedAt:         now.UTC(),
		Request:           request,
		Date:              date,
		PolicyID:          e.policy.ID,
		Regions:           regions,
		Status:            domain.SnapshotAnswered,
		MatchedVersionIDs: []string{},
		Validity:          domain.ValidityValid,
	}

	if !forceCompare && len(regions) == 1 {
		panel, evidence, _, err := retrieve.BuildPanel(e.policy, views, request, regions[0], now)
		if err != nil {
			return nil, err
		}
		e.addConflictWarnings(&panel)
		snapshot.Kind = domain.SnapshotRetrieve
		snapshot.Answer = panel.Answer
		snapshot.Evidence = evidence
		snapshot.Warnings = panel.Warnings
		snapshot.MatchedVersionIDs = append([]string(nil), panel.FilterTrace.ApplicableVersionIDs...)
	} else {
		snapshot.Kind = domain.SnapshotCompare
		panels := make([]domain.RegionPanel, 0, len(regions))
		warningSet := make(map[string]struct{})
		matchedSet := make(map[string]struct{})
		for _, region := range regions {
			panel, _, warnings, err := retrieve.BuildPanel(e.policy, views, request, region, now)
			if err != nil {
				return nil, err
			}
			e.addConflictWarnings(&panel)
			panels = append(panels, panel)
			for _, warning := range warnings {
				warningSet[warning] = struct{}{}
			}
			for _, warning := range panel.Warnings {
				warningSet[warning] = struct{}{}
			}
			for _, versionID := range panel.FilterTrace.ApplicableVersionIDs {
				matchedSet[versionID] = struct{}{}
			}
		}
		snapshot.Panels = panels
		snapshot.Comparison = retrieve.BuildComparison(e.policy, date, regions, panels)
		for warning := range warningSet {
			snapshot.Warnings = append(snapshot.Warnings, warning)
		}
		sort.Strings(snapshot.Warnings)
		for versionID := range matchedSet {
			snapshot.MatchedVersionIDs = append(snapshot.MatchedVersionIDs, versionID)
		}
		sort.Strings(snapshot.MatchedVersionIDs)
	}

	if err := e.store.SaveSnapshot(snapshot); err != nil {
		return nil, fmt.Errorf("归档查询快照失败: %w", err)
	}
	return snapshot, nil
}

func (e *Engine) addConflictWarnings(panel *domain.RegionPanel) {
	associated := make(map[string]struct{})
	for _, view := range panel.Scopes {
		if !view.Applicable {
			continue
		}
		for _, conflictID := range view.ConflictIDs {
			associated[conflictID] = struct{}{}
		}
	}
	for _, item := range e.conflicts {
		if _, ok := associated[item.ID]; !ok || item.Status != domain.ConflictOpen {
			continue
		}
		panel.Warnings = append(panel.Warnings, "适用版本存在未解决冲突 "+item.ID+"（"+item.Type+"）："+item.Summary)
	}
	sort.Strings(panel.Warnings)
}

func (e *Engine) Query(request QueryRequest) (*domain.Snapshot, error) {
	return e.buildSnapshot(request, false)
}

func (e *Engine) Compare(request QueryRequest) (*domain.Snapshot, error) {
	return e.buildSnapshot(request, true)
}

func (e *Engine) SearchEvidence(request QueryRequest) ([]domain.Evidence, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if request.PolicyID != "" && request.PolicyID != e.policy.ID {
		return nil, domain.NewNotFoundError("制度", request.PolicyID)
	}
	date := strings.TrimSpace(request.Date)
	if date == "" {
		date = e.Clock().Format(domain.DateLayout)
	}
	regions, err := retrieve.NormalizeRegions(e.policy, request.Regions, request.Region)
	if err != nil {
		return nil, err
	}
	views, err := retrieve.ResolveScopes(e.policy, date)
	if err != nil {
		return nil, err
	}
	applicable := make([]domain.ScopeView, 0)
	for _, view := range views {
		if view.Applicable && containsString(regions, view.Region) {
			applicable = append(applicable, view)
		}
	}
	limit := request.Limit
	if limit == 0 {
		limit = 50
	}
	return retrieve.Search(e.policy, applicable, request.Question, limit), nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (e *Engine) recheckSnapshotLocked(snapshot *domain.Snapshot) *domain.Recheck {
	views, err := retrieve.ResolveScopes(e.policy, snapshot.Date)
	if err != nil {
		recheck := &domain.Recheck{Validity: domain.ValidityValid, CheckedAt: e.Clock().UTC(),
			Details: []string{"快照日期无法重新解析，保留原归档状态：" + err.Error()}}
		snapshot.Recheck = recheck
		return recheck
	}
	viewByID := make(map[string]domain.ScopeView, len(views))
	for _, view := range views {
		viewByID[view.VersionID] = view
	}
	details := make([]string, 0)
	invalidatedBy := make([]domain.VersionRef, 0)
	invalid := false
	for _, versionID := range snapshot.MatchedVersionIDs {
		view, ok := viewByID[versionID]
		if !ok || view.Applicable {
			continue
		}
		invalid = true
		if view.State == domain.ScopeSuperseded && view.SupersededBy != nil {
			details = append(details, fmt.Sprintf(
				"快照日期 %s 依据的版本 %s（%s）已被 %s（%s，自 %s 生效）替代，相关答案失效。",
				snapshot.Date, versionID, view.Version, view.SupersededBy.Version, view.SupersededBy.ID, view.SupersededBy.EffectiveFrom))
			invalidatedBy = append(invalidatedBy, *view.SupersededBy)
		} else {
			details = append(details, fmt.Sprintf("快照日期 %s 依据的版本 %s（%s）在当前生效规则下不再适用。",
				snapshot.Date, versionID, view.Version))
		}
	}
	recheck := &domain.Recheck{CheckedAt: e.Clock().UTC()}
	if invalid {
		recheck.Validity = domain.ValidityInvalidated
		recheck.Details = details
		recheck.InvalidatedBy = uniqueVersionRefs(invalidatedBy)
		snapshot.Validity = domain.ValidityInvalidated
	} else {
		recheck.Validity = domain.ValidityValid
		recheck.Details = []string{fmt.Sprintf("快照日期 %s 依据的版本在其查询日期仍适用，答案有效。", snapshot.Date)}
		snapshot.Validity = domain.ValidityValid
	}
	snapshot.Recheck = recheck
	return recheck
}

func uniqueVersionRefs(refs []domain.VersionRef) []domain.VersionRef {
	seen := make(map[string]struct{})
	result := make([]domain.VersionRef, 0, len(refs))
	for _, ref := range refs {
		if _, ok := seen[ref.ID]; ok {
			continue
		}
		seen[ref.ID] = struct{}{}
		result = append(result, ref)
	}
	return result
}

func (e *Engine) ListSnapshots() ([]domain.SnapshotMeta, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	metas, err := e.store.ListSnapshotMetas()
	if err != nil {
		return nil, err
	}
	for i := range metas {
		snapshot, err := e.store.LoadSnapshot(metas[i].ID)
		if err != nil {
			return nil, err
		}
		e.recheckSnapshotLocked(snapshot)
		if err := e.store.SaveSnapshot(snapshot); err != nil {
			return nil, err
		}
		metas[i].Validity = snapshot.Validity
		metas[i].Recheck = snapshot.Recheck
	}
	sort.SliceStable(metas, func(i, j int) bool { return metas[i].CreatedAt.Before(metas[j].CreatedAt) })
	return metas, nil
}

func (e *Engine) GetSnapshot(id string) (*domain.Snapshot, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	snapshot, err := e.store.LoadSnapshot(id)
	if err != nil {
		return nil, err
	}
	e.recheckSnapshotLocked(snapshot)
	if err := e.store.SaveSnapshot(snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}
