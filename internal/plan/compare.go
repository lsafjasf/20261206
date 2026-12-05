package plan

import (
	"sort"
	"strconv"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/filter"
)

func (s *Service) Compare(planID string, leftVersion, rightVersion int) (domain.CompareResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	left, err := s.readVersion(planID, leftVersion)
	if err != nil {
		return domain.CompareResult{}, err
	}
	right, err := s.readVersion(planID, rightVersion)
	if err != nil {
		return domain.CompareResult{}, err
	}
	changes, changeBroad := filter.CompareConditions(left.Filters, right.Filters)
	newBroad := newlyBroad(left.BroadConditions, append(filter.InherentBroad(right.Filters), changeBroad...))
	delta := estimateDelta(left, right)
	broadening := len(changeBroad) > 0 || delta.RecallDelta > 0
	return domain.CompareResult{
		PlanID:             planID,
		Left:               s.view(left),
		Right:              s.view(right),
		FilterChanges:      changes,
		EstimateDelta:      delta,
		Broadening:         broadening,
		NewBroadConditions: newBroad,
	}, nil
}

func estimateDelta(left, right domain.Version) domain.EstimateDelta {
	delta := domain.EstimateDelta{
		RecallDelta:     right.Estimate.EstimatedRecall - left.Estimate.EstimatedRecall,
		CostDelta:       round(right.Estimate.Cost.Total-left.Estimate.Cost.Total, 4),
		RiskFrom:        left.Estimate.Permissions.MaximumRisk,
		RiskTo:          right.Estimate.Permissions.MaximumRisk,
		CrossTenantFrom: left.Estimate.Permissions.CrossTenant,
		CrossTenantTo:   right.Estimate.Permissions.CrossTenant,
	}
	if left.Estimate.EstimatedRecall > 0 {
		delta.RecallPercent = round(float64(delta.RecallDelta)/float64(left.Estimate.EstimatedRecall)*100, 2)
	}
	if left.Estimate.Cost.Total > 0 {
		delta.CostPercent = round(delta.CostDelta/left.Estimate.Cost.Total*100, 2)
	}
	leftScopes := scopeSet(left.Estimate.Permissions.Scopes)
	rightScopes := scopeSet(right.Estimate.Permissions.Scopes)
	for scope := range rightScopes {
		if !leftScopes[scope] {
			delta.AddedScopes = append(delta.AddedScopes, scope)
		}
	}
	for scope := range leftScopes {
		if !rightScopes[scope] {
			delta.RemovedScopes = append(delta.RemovedScopes, scope)
		}
	}
	sort.Strings(delta.AddedScopes)
	sort.Strings(delta.RemovedScopes)
	return delta
}

func scopeSet(scopes []domain.ScopeImpact) map[string]bool {
	result := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		result[scope.Scope] = true
	}
	return result
}

func newlyBroad(left []domain.BroadCondition, right []domain.BroadCondition) []domain.BroadCondition {
	existing := make(map[string]bool, len(left))
	for _, item := range left {
		existing[item.Fingerprint] = true
	}
	var result []domain.BroadCondition
	for _, item := range filter.DeduplicateBroad(right) {
		if !existing[item.Fingerprint] {
			result = append(result, item)
		}
	}
	return result
}

func (s *Service) ComparePath(planID string, left, right string) (domain.CompareResult, error) {
	leftVersion, err := strconv.Atoi(left)
	if err != nil {
		return domain.CompareResult{}, ErrInvalidInput
	}
	rightVersion, err := strconv.Atoi(right)
	if err != nil {
		return domain.CompareResult{}, ErrInvalidInput
	}
	return s.Compare(planID, leftVersion, rightVersion)
}
