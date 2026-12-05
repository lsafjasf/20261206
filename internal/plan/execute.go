package plan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/filter"
	"retrievalplan/internal/store"
)

type ConfirmRequest struct {
	Actor        string   `json:"actor"`
	Note         string   `json:"note"`
	Fingerprints []string `json:"fingerprints,omitempty"`
}

func (s *Service) Confirm(_ context.Context, planID string, versionNumber int, request ConfirmRequest) (domain.VersionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, err := s.readVersion(planID, versionNumber)
	if err != nil {
		return domain.VersionView{}, err
	}
	if len(version.BroadConditions) == 0 {
		return domain.VersionView{}, fmt.Errorf("%w: version has no broad conditions to confirm", ErrInvalidInput)
	}
	actor := strings.TrimSpace(request.Actor)
	if actor == "" {
		actor = "analyst"
	}
	requested := make(map[string]bool, len(request.Fingerprints))
	for _, fingerprint := range request.Fingerprints {
		requested[strings.TrimSpace(fingerprint)] = true
	}
	if len(requested) > 0 {
		known := make(map[string]bool, len(version.BroadConditions))
		for _, broad := range version.BroadConditions {
			known[broad.Fingerprint] = true
		}
		for fingerprint := range requested {
			if !known[fingerprint] {
				return domain.VersionView{}, fmt.Errorf("%w: fingerprint %q does not belong to this version", ErrInvalidInput, fingerprint)
			}
		}
	}
	already := make(map[string]bool, len(version.Confirmations))
	for _, confirmation := range version.Confirmations {
		already[confirmation.Fingerprint] = true
	}
	for _, broad := range version.BroadConditions {
		if len(requested) > 0 && !requested[broad.Fingerprint] {
			continue
		}
		if already[broad.Fingerprint] {
			continue
		}
		version.Confirmations = append(version.Confirmations, domain.Confirmation{
			Fingerprint: broad.Fingerprint,
			Actor:       actor,
			Note:        strings.TrimSpace(request.Note),
			ConfirmedAt: s.now(),
		})
	}
	missing := filter.MissingConfirmations(version.BroadConditions, version.Confirmations)
	version.Estimate.RequiresConfirmation = len(missing) > 0
	version.Estimate.UnconfirmedConditions = missing
	if err := s.store.WriteVersion(version); err != nil {
		return domain.VersionView{}, err
	}
	return s.view(version), nil
}

type SelectRequest struct {
	Actor              string                     `json:"actor"`
	Rationale          string                     `json:"rationale"`
	ComparedVersions   []int                      `json:"compared_versions,omitempty"`
	ExperimentSnapshot *domain.ExperimentSnapshot `json:"experiment_snapshot,omitempty"`
}

func (s *Service) Select(_ context.Context, planID string, versionNumber int, request SelectRequest) (domain.VersionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rationale := strings.TrimSpace(request.Rationale)
	if rationale == "" {
		return domain.VersionView{}, fmt.Errorf("%w: selection rationale is required", ErrInvalidInput)
	}
	actor := strings.TrimSpace(request.Actor)
	if actor == "" {
		actor = "analyst"
	}
	version, err := s.readVersion(planID, versionNumber)
	if err != nil {
		return domain.VersionView{}, err
	}
	for _, comparedVersion := range request.ComparedVersions {
		if comparedVersion < 1 {
			return domain.VersionView{}, fmt.Errorf("%w: compared versions must be positive", ErrInvalidInput)
		}
		if _, err := s.readVersion(planID, comparedVersion); err != nil {
			return domain.VersionView{}, fmt.Errorf("%w: compared version %d does not exist", ErrInvalidInput, comparedVersion)
		}
	}
	meta, err := s.store.ReadPlan(planID)
	if err != nil {
		return domain.VersionView{}, err
	}
	now := s.now()
	experiment := selectionExperiment(version, request.ExperimentSnapshot, now)
	selection := domain.Selection{
		Actor:              actor,
		Rationale:          rationale,
		ChosenVersion:      version.Version,
		ComparedVersions:   request.ComparedVersions,
		EstimateSnapshot:   version.Estimate,
		ExperimentSnapshot: experiment,
		SelectedAt:         now,
	}
	version.Selections = append(version.Selections, selection)
	version.Experiments = append(version.Experiments, experiment)
	meta.SelectedVersion = version.Version
	meta.UpdatedAt = now
	if err := s.store.WriteVersion(version); err != nil {
		return domain.VersionView{}, err
	}
	if err := s.store.WritePlan(meta); err != nil {
		return domain.VersionView{}, err
	}
	return s.view(version), nil
}

func selectionExperiment(version domain.Version, provided *domain.ExperimentSnapshot, now time.Time) domain.ExperimentSnapshot {
	experiment := domain.ExperimentSnapshot{}
	if provided != nil {
		experiment = *provided
	}
	if experiment.CapturedAt.IsZero() {
		experiment.CapturedAt = now
	}
	if experiment.DatasetVersion == "" {
		experiment.DatasetVersion = version.Estimate.DatasetVersion
	}
	if experiment.Source == "" {
		experiment.Source = "selection"
	}
	if experiment.FilterHash == "" {
		experiment.FilterHash = version.FilterHash
	}
	if experiment.Metrics == nil {
		experiment.Metrics = map[string]float64{}
	}
	if _, ok := experiment.Metrics["estimated_recall"]; !ok {
		experiment.Metrics["estimated_recall"] = float64(version.Estimate.EstimatedRecall)
	}
	if _, ok := experiment.Metrics["estimated_cost"]; !ok {
		experiment.Metrics["estimated_cost"] = version.Estimate.Cost.Total
	}
	if _, ok := experiment.Metrics["broad_conditions"]; !ok {
		experiment.Metrics["broad_conditions"] = float64(len(version.BroadConditions))
	}
	return experiment
}

type RollbackRequest struct {
	TargetVersion int    `json:"target_version"`
	Actor         string `json:"actor"`
	Rationale     string `json:"rationale"`
}

func (s *Service) Rollback(_ context.Context, planID string, request RollbackRequest) (domain.VersionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rationale := strings.TrimSpace(request.Rationale)
	if request.TargetVersion < 1 || rationale == "" {
		return domain.VersionView{}, fmt.Errorf("%w: target_version and rationale are required", ErrInvalidInput)
	}
	if err := validatePlanID(planID); err != nil {
		return domain.VersionView{}, err
	}
	actor := strings.TrimSpace(request.Actor)
	if actor == "" {
		actor = "analyst"
	}
	meta, err := s.store.ReadPlan(planID)
	if err != nil {
		return domain.VersionView{}, err
	}
	target, err := s.readVersion(planID, request.TargetVersion)
	if err != nil {
		return domain.VersionView{}, err
	}
	now := s.now()
	broad := filter.InherentBroad(target.Filters)
	estimate := s.estimate(target.Filters, broad, nil)
	version := domain.Version{
		PlanID:          planID,
		Version:         meta.LatestVersion + 1,
		ParentVersion:   meta.LatestVersion,
		Strategy:        "rollback",
		Title:           fmt.Sprintf("%s (rollback of v%d)", target.Title, target.Version),
		Description:     "Rollback creates a new immutable version from v" + fmt.Sprint(target.Version),
		CreatedBy:       actor,
		CreatedAt:       now,
		Filters:         append([]domain.Condition(nil), target.Filters...),
		FilterHash:      filter.FilterHash(target.Filters),
		Estimate:        estimate,
		BroadConditions: broad,
		RollbackPoint: &domain.RollbackPoint{
			TargetVersion: target.Version,
			TargetFile:    store.RelativeVersionFile(target.Version),
			FilterHash:    target.FilterHash,
			RecordedAt:    now,
			Reason:        rationale,
			Actor:         actor,
		},
	}
	experiment := selectionExperiment(version, nil, now)
	version.Experiments = append(version.Experiments, experiment)
	version.Selections = append(version.Selections, domain.Selection{
		Actor:              actor,
		Rationale:          "rollback: " + rationale,
		ChosenVersion:      version.Version,
		ComparedVersions:   []int{target.Version, meta.LatestVersion},
		EstimateSnapshot:   estimate,
		ExperimentSnapshot: experiment,
		SelectedAt:         now,
	})
	if err := s.store.WriteVersion(version); err != nil {
		return domain.VersionView{}, err
	}
	meta.LatestVersion = version.Version
	meta.SelectedVersion = version.Version
	meta.UpdatedAt = now
	if err := s.store.WritePlan(meta); err != nil {
		return domain.VersionView{}, err
	}
	return s.view(version), nil
}

type ExecuteRequest struct {
	Limit          int  `json:"limit"`
	IncludeRecords bool `json:"include_records"`
	ForceRefresh   bool `json:"force_refresh"`
}

func (s *Service) Execute(_ context.Context, planID string, versionNumber int, request ExecuteRequest) (domain.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, err := s.readVersion(planID, versionNumber)
	if err != nil {
		return domain.Execution{}, err
	}
	missing := filter.MissingConfirmations(version.BroadConditions, version.Confirmations)
	if len(missing) > 0 {
		return domain.Execution{}, &GateError{Missing: missingBroad(version.BroadConditions, missing)}
	}
	if request.Limit <= 0 {
		request.Limit = 1000
	}
	if request.Limit > 10000 {
		request.Limit = 10000
	}
	requestKey := cacheRequestKey(planID, version, s.mock.DatasetVersion(), request)
	now := s.now()
	var verificationNotes []string
	if !request.ForceRefresh {
		env, cacheErr := s.store.ReadCache(planID, versionNumber, requestKey)
		switch {
		case cacheErr == nil:
			if validCache(env, planID, versionNumber, version.FilterHash, s.mock.DatasetVersion(), request, requestKey) {
				env.Recall.PlanID = planID
				env.Recall.Version = versionNumber
				diff := s.diffScope(planID, version, 25)
				execution := domain.Execution{
					PlanID: planID, Version: versionNumber, FilterHash: version.FilterHash,
					CacheKey: requestKey, CacheHit: true, DatasetVersion: env.DatasetVersion,
					Predicted: version.Estimate, Recall: env.Recall, DiffScope: diff,
					FailureLogPath: "failures.json",
					Verification: domain.Verification{
						Status: "ok",
						Notes:  []string{"served from cache bound to this plan version"},
					},
					ExecutedAt: now,
				}
				if len(env.Recall.Failures) > 0 {
					execution.Verification.Status = "attention"
					execution.Verification.Notes = append(execution.Verification.Notes,
						fmt.Sprintf("%d record-level failure(s) were captured in the cached result", len(env.Recall.Failures)))
				}
				return execution, nil
			}
			verificationNotes = append(verificationNotes, "ignored cache entry whose version/filter binding did not match")
		case errors.Is(cacheErr, store.ErrNotFound):
		default:
			verificationNotes = append(verificationNotes, "cache read failed: "+cacheErr.Error())
		}
	} else {
		verificationNotes = append(verificationNotes, "cache bypassed by force_refresh")
	}

	recall := s.mock.Recall(version.Filters, request.Limit, request.IncludeRecords)
	recall.PlanID = planID
	recall.Version = versionNumber
	diff := s.diffScope(planID, version, 25)
	verification := domain.Verification{Status: "ok", Notes: verificationNotes}
	if recall.TotalMatched != version.Estimate.EstimatedRecall {
		verification.Status = "attention"
		verification.Notes = append(verification.Notes,
			fmt.Sprintf("actual recall %d differs from estimate %d", recall.TotalMatched, version.Estimate.EstimatedRecall))
	}
	if len(recall.Failures) > 0 {
		verification.Status = "attention"
		verification.Notes = append(verification.Notes,
			fmt.Sprintf("%d record-level failure(s); inspect failures.json", len(recall.Failures)))
	}
	if diff != nil && diff.Truncated {
		verification.Notes = append(verification.Notes, "diff sample was truncated; counts cover the full local mock scan")
	}
	execution := domain.Execution{
		PlanID:         planID,
		Version:        versionNumber,
		FilterHash:     version.FilterHash,
		CacheKey:       requestKey,
		CacheHit:       false,
		DatasetVersion: s.mock.DatasetVersion(),
		Predicted:      version.Estimate,
		Recall:         recall,
		DiffScope:      diff,
		FailureLogPath: "failures.json",
		Verification:   verification,
		ExecutedAt:     now,
	}
	env := domain.CacheEnvelope{
		PlanID: planID, PlanVersion: versionNumber, FilterHash: version.FilterHash,
		DatasetVersion: s.mock.DatasetVersion(), RequestKey: requestKey,
		Limit: request.Limit, CreatedAt: now, Recall: recall,
	}
	if err := s.store.WriteCache(env); err != nil {
		return execution, err
	}
	failureLog := domain.FailureLog{
		PlanID: planID, Version: versionNumber, Source: "execution",
		CapturedAt: now, Failures: recall.Failures,
	}
	if err := s.store.AppendFailures(failureLog); err != nil {
		return execution, err
	}
	return execution, nil
}

func (s *Service) diffScope(planID string, version domain.Version, sampleLimit int) *domain.DiffScope {
	if version.ParentVersion < 1 {
		return nil
	}
	parent, err := s.readVersion(planID, version.ParentVersion)
	if err != nil {
		return nil
	}
	currentScan := s.mock.Scan(version.Filters)
	parentScan := s.mock.Scan(parent.Filters)
	parentIDs := make(map[string]bool, len(parentScan.IDs))
	for _, id := range parentScan.IDs {
		parentIDs[id] = true
	}
	currentIDs := make(map[string]bool, len(currentScan.IDs))
	for _, id := range currentScan.IDs {
		currentIDs[id] = true
	}
	var added, removed []string
	for _, id := range currentScan.IDs {
		if !parentIDs[id] {
			added = append(added, id)
		}
	}
	for _, id := range parentScan.IDs {
		if !currentIDs[id] {
			removed = append(removed, id)
		}
	}
	if sampleLimit <= 0 {
		sampleLimit = 25
	}
	if sampleLimit > 200 {
		sampleLimit = 200
	}
	addedSample := append([]string(nil), added...)
	removedSample := append([]string(nil), removed...)
	if len(addedSample) > sampleLimit {
		addedSample = addedSample[:sampleLimit]
	}
	if len(removedSample) > sampleLimit {
		removedSample = removedSample[:sampleLimit]
	}
	return &domain.DiffScope{
		AgainstVersion: version.ParentVersion,
		AddedCount:     len(added),
		RemovedCount:   len(removed),
		AddedSample:    addedSample,
		RemovedSample:  removedSample,
		SampleLimit:    sampleLimit,
		Truncated:      len(added) > sampleLimit || len(removed) > sampleLimit,
	}
}

func (s *Service) Caches(planID string) ([]domain.CacheEnvelope, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := validatePlanID(planID); err != nil {
		return nil, err
	}
	if _, err := s.store.ReadPlan(planID); errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return s.store.ListCaches(planID)
}

func (s *Service) Failures(limit int) ([]domain.FailureLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.ListFailures(limit)
}

func cacheRequestKey(planID string, version domain.Version, datasetVersion string, request ExecuteRequest) string {
	material := fmt.Sprintf("%s|%d|%s|%s|%d|%t", planID, version.Version, version.FilterHash,
		datasetVersion, request.Limit, request.IncludeRecords)
	sum := sha256.Sum256([]byte(material))
	return hex.EncodeToString(sum[:])
}

func validCache(env domain.CacheEnvelope, planID string, version int, filterHash, datasetVersion string, request ExecuteRequest, requestKey string) bool {
	return env.PlanID == planID &&
		env.PlanVersion == version &&
		env.FilterHash == filterHash &&
		env.DatasetVersion == datasetVersion &&
		env.RequestKey == requestKey &&
		env.Limit == request.Limit &&
		(env.Recall.TotalMatched >= 0)
}

func missingBroad(broad []domain.BroadCondition, missing []string) []domain.BroadCondition {
	missingSet := make(map[string]bool, len(missing))
	for _, fingerprint := range missing {
		missingSet[fingerprint] = true
	}
	var result []domain.BroadCondition
	for _, item := range broad {
		if missingSet[item.Fingerprint] {
			result = append(result, item)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FilterID < result[j].FilterID })
	return result
}
