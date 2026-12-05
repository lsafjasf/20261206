package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/filter"
	"retrievalplan/internal/store"
)

type ChangeSpec struct {
	Action    string            `json:"action"`
	FilterID  string            `json:"filter_id,omitempty"`
	Condition *domain.Condition `json:"condition,omitempty"`
}

type CandidateSpec struct {
	Strategy    string             `json:"strategy"`
	Title       string             `json:"title,omitempty"`
	Description string             `json:"description,omitempty"`
	Filters     []domain.Condition `json:"filters"`
}

type CandidateRequest struct {
	BaseVersion     int                `json:"base_version"`
	Goal            string             `json:"goal"`
	CreatedBy       string             `json:"created_by"`
	ProposedFilters []domain.Condition `json:"proposed_filters,omitempty"`
	Variants        []CandidateSpec    `json:"variants,omitempty"`
	Changes         []ChangeSpec       `json:"changes,omitempty"`
}

type CandidateResult struct {
	Plan       domain.PlanMeta      `json:"plan"`
	Base       domain.VersionView   `json:"base"`
	Candidates []domain.VersionView `json:"candidates"`
}

func (s *Service) GenerateCandidates(_ context.Context, planID string, request CandidateRequest) (CandidateResult, error) {
	var result CandidateResult
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validatePlanID(planID); err != nil {
		return result, err
	}

	meta, err := s.store.ReadPlan(planID)
	if errors.Is(err, store.ErrNotFound) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, err
	}
	if request.BaseVersion == 0 {
		request.BaseVersion = meta.LatestVersion
	}
	base, err := s.readVersion(planID, request.BaseVersion)
	if err != nil {
		return result, err
	}
	request.CreatedBy = strings.TrimSpace(request.CreatedBy)
	if request.CreatedBy == "" {
		request.CreatedBy = "analyst"
	}

	specs, err := s.buildCandidateSpecs(base, request)
	if err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if len(specs) == 0 {
		return result, fmt.Errorf("%w: no candidate filters were supplied", ErrInvalidInput)
	}

	now := s.now()
	nextVersion := meta.LatestVersion + 1
	generated := make([]domain.Version, 0, len(specs))
	for _, spec := range specs {
		conditions, err := filter.Normalize(spec.Filters)
		if err != nil {
			return result, fmt.Errorf("%w: candidate %q: %v", ErrInvalidInput, spec.Strategy, err)
		}
		_, changeBroad := filter.CompareConditions(base.Filters, conditions)
		broad := filter.DeduplicateBroad(append(filter.InherentBroad(conditions), changeBroad...))
		estimate := s.estimate(conditions, broad, nil)
		title := strings.TrimSpace(spec.Title)
		if title == "" {
			title = base.Title + " / " + spec.Strategy
		}
		version := domain.Version{
			PlanID:          planID,
			Version:         nextVersion,
			ParentVersion:   base.Version,
			Strategy:        spec.Strategy,
			Title:           title,
			Description:     spec.Description,
			CreatedBy:       request.CreatedBy,
			CreatedAt:       now,
			Filters:         conditions,
			FilterHash:      filter.FilterHash(conditions),
			Estimate:        estimate,
			BroadConditions: broad,
			RollbackPoint: &domain.RollbackPoint{
				TargetVersion: base.Version,
				TargetFile:    store.RelativeVersionFile(base.Version),
				FilterHash:    base.FilterHash,
				RecordedAt:    now,
				Reason:        "parent snapshot before candidate generation",
			},
		}
		generated = append(generated, version)
		nextVersion++
	}
	versions := make([]domain.VersionView, 0, len(generated))
	for _, version := range generated {
		if err := s.store.WriteVersion(version); err != nil {
			return result, err
		}
		versions = append(versions, s.view(version))
	}
	meta.LatestVersion = nextVersion - 1
	meta.UpdatedAt = now
	if err := s.store.WritePlan(meta); err != nil {
		return result, err
	}
	result.Plan = meta
	result.Base = s.view(base)
	result.Candidates = versions
	return result, nil
}

func (s *Service) buildCandidateSpecs(base domain.Version, request CandidateRequest) ([]CandidateSpec, error) {
	if len(request.Variants) > 0 {
		specs := make([]CandidateSpec, 0, len(request.Variants))
		for index, variant := range request.Variants {
			strategy := strings.TrimSpace(variant.Strategy)
			if strategy == "" {
				strategy = fmt.Sprintf("candidate-%d", index+1)
			}
			filters := variant.Filters
			if len(filters) == 0 && len(request.ProposedFilters) > 0 {
				filters = request.ProposedFilters
			}
			if len(filters) == 0 {
				filters = base.Filters
			}
			specs = append(specs, CandidateSpec{
				Strategy: strategy, Title: variant.Title, Description: variant.Description, Filters: filters,
			})
		}
		return specs, nil
	}
	if len(request.ProposedFilters) > 0 {
		conditions, err := filter.Normalize(request.ProposedFilters)
		if err != nil {
			return nil, err
		}
		return []CandidateSpec{
			{Strategy: "as-proposed", Description: request.Goal, Filters: conditions},
			{
				Strategy:    "scope-bounded",
				Description: "restore scope filters dropped by the proposal",
				Filters:     restoreScopeFilters(base.Filters, conditions),
			},
		}, nil
	}
	if len(request.Changes) > 0 {
		proposed, err := applyChanges(base.Filters, request.Changes)
		if err != nil {
			return nil, err
		}
		guarded, err := applyGuardedChanges(base.Filters, request.Changes)
		if err != nil {
			return nil, err
		}
		return []CandidateSpec{
			{Strategy: "as-proposed", Description: request.Goal, Filters: proposed},
			{
				Strategy:    "guarded",
				Description: "only add or narrow filters; removals and weakening are withheld",
				Filters:     guarded,
			},
		}, nil
	}
	return nil, errors.New("provide proposed_filters, changes, or variants")
}

func restoreScopeFilters(base, proposed []domain.Condition) []domain.Condition {
	result := append([]domain.Condition(nil), proposed...)
	present := make(map[string]bool, len(proposed))
	for _, condition := range proposed {
		present[condition.Field] = true
	}
	scopeFields := map[string]bool{
		"tenant": true, "department": true, "region": true,
		"classification": true, "owner": true,
	}
	for _, condition := range base {
		if scopeFields[condition.Field] && !present[condition.Field] {
			result = append(result, condition)
			present[condition.Field] = true
		}
	}
	return result
}

func applyChanges(base []domain.Condition, changes []ChangeSpec) ([]domain.Condition, error) {
	working := append([]domain.Condition(nil), base...)
	for index, change := range changes {
		action := strings.ToLower(strings.TrimSpace(change.Action))
		switch action {
		case "add":
			if change.Condition == nil {
				return nil, fmt.Errorf("changes[%d]: condition is required for add", index)
			}
			working = append(working, *change.Condition)
		case "remove":
			filterID := strings.TrimSpace(change.FilterID)
			if filterID == "" {
				return nil, fmt.Errorf("changes[%d]: filter_id is required for remove", index)
			}
			position := indexOfCondition(working, filterID)
			if position < 0 {
				return nil, fmt.Errorf("changes[%d]: filter %q not found", index, filterID)
			}
			working = append(working[:position], working[position+1:]...)
		case "replace":
			filterID := strings.TrimSpace(change.FilterID)
			if filterID == "" || change.Condition == nil {
				return nil, fmt.Errorf("changes[%d]: filter_id and condition are required for replace", index)
			}
			position := indexOfCondition(working, filterID)
			if position < 0 {
				return nil, fmt.Errorf("changes[%d]: filter %q not found", index, filterID)
			}
			replacement := *change.Condition
			if replacement.ID == "" {
				replacement.ID = filterID
			}
			working[position] = replacement
		default:
			return nil, fmt.Errorf("changes[%d]: unsupported action %q", index, change.Action)
		}
	}
	return working, nil
}

func applyGuardedChanges(base []domain.Condition, changes []ChangeSpec) ([]domain.Condition, error) {
	working := append([]domain.Condition(nil), base...)
	for index, change := range changes {
		action := strings.ToLower(strings.TrimSpace(change.Action))
		if action != "add" && action != "replace" {
			continue
		}
		candidate, err := applyChanges(working, []ChangeSpec{change})
		if err != nil {
			return nil, fmt.Errorf("changes[%d]: %w", index, err)
		}
		changesList, _ := filter.CompareConditions(working, candidate)
		broadening := false
		for _, item := range changesList {
			if item.Broadening {
				broadening = true
			}
		}
		if !broadening {
			working = candidate
		}
	}
	return working, nil
}

func indexOfCondition(conditions []domain.Condition, id string) int {
	for index, condition := range conditions {
		if condition.ID == id {
			return index
		}
	}
	return -1
}
