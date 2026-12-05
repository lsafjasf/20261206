package plan

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/filter"
	"retrievalplan/internal/mock"
	"retrievalplan/internal/store"
)

var (
	ErrNotFound      = errors.New("plan or version not found")
	ErrPlanExists    = errors.New("plan already exists")
	ErrInvalidInput  = errors.New("invalid input")
	ErrNotExecutable = errors.New("plan version is not executable")
)

type GateError struct {
	Missing []domain.BroadCondition
}

func (e *GateError) Error() string {
	return fmt.Sprintf("%d broad condition(s) are not confirmed", len(e.Missing))
}

type Service struct {
	store *store.Store
	mock  *mock.Provider
	now   func() time.Time
	mu    sync.RWMutex
}

func New(store *store.Store, provider *mock.Provider) *Service {
	return &Service{
		store: store,
		mock:  provider,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

type CreatePlanRequest struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Domain      string             `json:"domain"`
	Description string             `json:"description"`
	CreatedBy   string             `json:"created_by"`
	Filters     []domain.Condition `json:"filters"`
}

type CreatePlanResult struct {
	Plan    domain.PlanMeta    `json:"plan"`
	Version domain.VersionView `json:"version"`
}

func (s *Service) CreatePlan(_ context.Context, request CreatePlanRequest) (CreatePlanResult, error) {
	var result CreatePlanResult
	request.ID = strings.TrimSpace(request.ID)
	if err := store.ValidatePlanID(request.ID); err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		request.Name = request.ID
	}
	request.Domain = strings.TrimSpace(request.Domain)
	if request.Domain == "" {
		request.Domain = "retrieval"
	}
	request.CreatedBy = strings.TrimSpace(request.CreatedBy)
	if request.CreatedBy == "" {
		request.CreatedBy = "analyst"
	}
	conditions, err := filter.Normalize(request.Filters)
	if err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.store.ReadPlan(request.ID); err == nil {
		return result, ErrPlanExists
	} else if !errors.Is(err, store.ErrNotFound) {
		return result, err
	}

	now := s.now()
	broad := filter.InherentBroad(conditions)
	estimate := s.estimate(conditions, broad, nil)
	version := domain.Version{
		PlanID:          request.ID,
		Version:         1,
		Strategy:        "initial",
		Title:           request.Name,
		Description:     request.Description,
		CreatedBy:       request.CreatedBy,
		CreatedAt:       now,
		Filters:         conditions,
		FilterHash:      filter.FilterHash(conditions),
		Estimate:        estimate,
		BroadConditions: broad,
	}
	meta := domain.PlanMeta{
		ID:            request.ID,
		Name:          request.Name,
		Domain:        request.Domain,
		Description:   request.Description,
		CreatedBy:     request.CreatedBy,
		CreatedAt:     now,
		UpdatedAt:     now,
		LatestVersion: 1,
	}
	if err := s.store.WriteVersion(version); err != nil {
		return result, err
	}
	if err := s.store.WritePlan(meta); err != nil {
		return result, err
	}
	result.Plan = meta
	result.Version = s.view(version)
	return result, nil
}

func (s *Service) ListPlans() ([]domain.PlanMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.ListPlans()
}

func (s *Service) GetPlan(planID string) (domain.PlanMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := validatePlanID(planID); err != nil {
		return domain.PlanMeta{}, err
	}
	meta, err := s.store.ReadPlan(planID)
	if errors.Is(err, store.ErrNotFound) {
		return meta, ErrNotFound
	}
	return meta, err
}

func (s *Service) ListVersions(planID string) ([]domain.VersionView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := validatePlanID(planID); err != nil {
		return nil, err
	}
	versions, err := s.store.ListVersions(planID)
	if err != nil {
		return nil, err
	}
	views := make([]domain.VersionView, 0, len(versions))
	for _, version := range versions {
		views = append(views, s.view(version))
	}
	if len(views) == 0 {
		return views, ErrNotFound
	}
	return views, nil
}

func (s *Service) GetVersion(planID string, number int) (domain.VersionView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, err := s.readVersion(planID, number)
	if err != nil {
		return domain.VersionView{}, err
	}
	return s.view(version), nil
}

func (s *Service) Preview(planID string, number int) (domain.VersionView, error) {
	return s.GetVersion(planID, number)
}

func (s *Service) readVersion(planID string, number int) (domain.Version, error) {
	if err := validatePlanID(planID); err != nil {
		return domain.Version{}, err
	}
	version, err := s.store.ReadVersion(planID, number)
	if errors.Is(err, store.ErrNotFound) {
		return version, ErrNotFound
	}
	return version, err
}

func validatePlanID(planID string) error {
	if err := store.ValidatePlanID(planID); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return nil
}

func (s *Service) view(version domain.Version) domain.VersionView {
	missing := filter.MissingConfirmations(version.BroadConditions, version.Confirmations)
	view := domain.VersionView{
		PlanID:               version.PlanID,
		Version:              version.Version,
		ParentVersion:        version.ParentVersion,
		Strategy:             version.Strategy,
		Title:                version.Title,
		Description:          version.Description,
		CreatedBy:            version.CreatedBy,
		CreatedAt:            version.CreatedAt,
		Filters:              version.Filters,
		FilterHash:           version.FilterHash,
		Estimate:             version.Estimate,
		BroadConditions:      version.BroadConditions,
		Confirmations:        version.Confirmations,
		Selections:           version.Selections,
		Experiments:          version.Experiments,
		RollbackPoint:        version.RollbackPoint,
		Executable:           len(missing) == 0,
		MissingConfirmations: missing,
	}
	view.Estimate.RequiresConfirmation = len(missing) > 0
	view.Estimate.UnconfirmedConditions = missing
	return view
}

func (s *Service) estimate(conditions []domain.Condition, broad []domain.BroadCondition, confirmations []domain.Confirmation) domain.Estimate {
	scan := s.mock.Scan(conditions)
	permissions := estimatePermissions(conditions, broad)
	cost := estimateCost(scan.TotalMatched, permissions)
	missing := filter.MissingConfirmations(broad, confirmations)
	failures := scan.Failures
	if len(failures) > 50 {
		failures = failures[:50]
	}
	ratio := 0.0
	if s.mock.TotalRecords() > 0 {
		ratio = float64(scan.TotalMatched) / float64(s.mock.TotalRecords())
	}
	return domain.Estimate{
		Method:                "local_mock_full_scan",
		DatasetVersion:        s.mock.DatasetVersion(),
		TotalRecords:          s.mock.TotalRecords(),
		EstimatedRecall:       scan.TotalMatched,
		RecallRatio:           round(ratio, 4),
		Cost:                  cost,
		Permissions:           permissions,
		BroadConditions:       broad,
		RequiresConfirmation:  len(missing) > 0,
		UnconfirmedConditions: missing,
		EstimatedAt:           s.now(),
		Failures:              failures,
	}
}

func estimateCost(recall int, permissions domain.PermissionImpact) domain.CostEstimate {
	base := 1.0
	perRecord := 0.002
	premium := 0.0
	switch permissions.MaximumRisk {
	case "high":
		premium = 1.5
	case "critical":
		premium = 3.0
	case "medium":
		premium = 0.5
	}
	total := base + float64(recall)*perRecord + premium
	return domain.CostEstimate{
		Currency:          "credits",
		Base:              round(base, 4),
		PerRecord:         perRecord,
		PermissionPremium: round(premium, 4),
		Total:             round(total, 4),
		Formula:           "1.0 base + recall*0.002 + permission premium",
	}
}

func estimatePermissions(conditions []domain.Condition, broad []domain.BroadCondition) domain.PermissionImpact {
	fieldScopes := map[string]string{
		"id":             "records:read",
		"tenant":         "tenant:read",
		"department":     "directory:read",
		"region":         "geo:read",
		"classification": "classification:read",
		"status":         "records:read",
		"owner":          "identity:read",
		"created_at":     "records:read",
		"amount":         "finance:read",
		"tags":           "records:read",
		"channel":        "records:read",
		"summary":        "content:read",
	}
	scopeFields := make(map[string][]string)
	sensitive := false
	for _, condition := range conditions {
		scope := fieldScopes[condition.Field]
		scopeFields[scope] = append(scopeFields[scope], condition.Field)
		if condition.Field == "amount" || condition.Field == "summary" || condition.Field == "owner" {
			sensitive = true
		}
		if condition.Field == "classification" {
			for _, value := range condition.Values {
				if strings.EqualFold(value, "restricted") || strings.EqualFold(value, "confidential") {
					sensitive = true
				}
			}
		}
	}
	crossTenant := true
	for _, condition := range conditions {
		if condition.Field == "tenant" && condition.Operator != domain.OpContains && condition.Operator != domain.OpPrefix {
			crossTenant = false
		}
	}
	scopes := make([]domain.ScopeImpact, 0, len(scopeFields))
	maxRisk := "low"
	for scope, fields := range scopeFields {
		risk := "medium"
		reason := "filters read fields governed by " + scope
		if scope == "identity:read" || scope == "finance:read" || scope == "content:read" {
			risk = "high"
		}
		if scope == "classification:read" && sensitive {
			risk = "high"
		}
		if len(broad) > 0 && (scope == "records:read" || scope == "tenant:read") {
			risk = "high"
		}
		if risk == "high" {
			maxRisk = "high"
		} else if risk == "medium" && maxRisk == "low" {
			maxRisk = "medium"
		}
		scopes = append(scopes, domain.ScopeImpact{
			Scope: scope, Risk: risk, Fields: fields, Reason: reason,
		})
	}
	if crossTenant {
		scopes = append(scopes, domain.ScopeImpact{
			Scope: "tenant:any", Risk: "high",
			Reason: "no tenant filter is present; the plan may cross tenant boundaries",
		})
		maxRisk = "high"
	}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i].Scope < scopes[j].Scope })
	classes := []string{"all"}
	for _, condition := range conditions {
		if condition.Field == "classification" {
			classes = append([]string(nil), condition.Values...)
			break
		}
	}
	return domain.PermissionImpact{
		Scopes:        scopes,
		DataClasses:   classes,
		CrossTenant:   crossTenant,
		MaximumRisk:   maxRisk,
		SensitiveData: sensitive,
	}
}

func round(value float64, places int) float64 {
	scale := math.Pow10(places)
	return math.Round(value*scale) / scale
}
