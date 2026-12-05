package app

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound    = errors.New("run or branch not found")
	ErrInvalid     = errors.New("invalid request")
	ErrNoRetryable = errors.New("no failed branches to retry")
)

type Service struct {
	store *Store
	now   func() time.Time
}

func NewService(store *Store) *Service {
	return &Service{store: store, now: time.Now}
}

func (service *Service) CreateRun(actor Actor, request CreateRunRequest) (Run, error) {
	if !actor.Can(PermissionRunsWrite) {
		return Run{}, ErrForbidden
	}
	answer := strings.TrimSpace(request.Answer)
	if answer == "" {
		return Run{}, fmt.Errorf("%w: answer is required", ErrInvalid)
	}
	if utf8.RuneCountInString(answer) > 12000 {
		return Run{}, fmt.Errorf("%w: answer exceeds 12000 characters", ErrInvalid)
	}
	variants := normalizeVariants(request.Variants)
	if len(variants) > 12 {
		return Run{}, fmt.Errorf("%w: at most 12 variants are allowed", ErrInvalid)
	}
	modelVersion := strings.TrimSpace(request.ModelVersion)
	if modelVersion == "" {
		modelVersion = "mock-1.2"
	}
	if !SupportedModel(modelVersion) {
		return Run{}, fmt.Errorf("%w: unsupported model version", ErrInvalid)
	}
	if len(request.FailureDefinitions) > 20 {
		return Run{}, fmt.Errorf("%w: at most 20 failure definitions are allowed", ErrInvalid)
	}
	failures := normalizeFailures(request.FailureDefinitions)
	for _, failure := range failures {
		if failure.Variant == "" && failure.Match == "" {
			return Run{}, fmt.Errorf("%w: failure definitions need a variant or match value", ErrInvalid)
		}
	}
	if len(request.Protected) > 50 {
		return Run{}, fmt.Errorf("%w: at most 50 protected terms are allowed", ErrInvalid)
	}

	now := service.now().UTC()
	baselineID := newID("base")
	title := strings.TrimSpace(request.Title)
	if title == "" {
		title = runTitle(answer)
	}
	run := Run{
		ID:        newID("run"),
		Title:     title,
		Status:    RunPartial,
		CreatedAt: now,
		UpdatedAt: now,
		Baseline: Baseline{
			ID:                 baselineID,
			Answer:             answer,
			Variants:           variants,
			ModelVersion:       modelVersion,
			Protected:          ExtractProtected(answer, request.Protected),
			FailureDefinitions: failures,
			CreatedAt:          now,
		},
		Branches:  make([]Branch, 0, len(variants)),
		Snapshots: make([]Snapshot, 0, len(variants)),
	}
	for index, variant := range variants {
		branch := Branch{
			ID:      stableBranchID(variant, index),
			Variant: variant,
			Label:   fmt.Sprintf("Variant %02d · %s", index+1, variant),
			Status:  BranchFailed,
		}
		attempt, snapshot := service.executeAttempt(run.ID, run.Baseline, branch, 1, nil)
		branch.Attempts = []Attempt{attempt}
		branch.CurrentAttemptID = attempt.ID
		branch.Status = branchStatus(attempt)
		run.Branches = append(run.Branches, branch)
		run.Snapshots = append(run.Snapshots, snapshot)
	}
	run.Status = computeRunStatus(run.Branches)

	archive := ArchiveRecord{
		ID:                 newID("arc"),
		Action:             "run.created",
		CreatedAt:          now,
		Actor:              actor,
		Permissions:        PermissionsFor(actor.Role),
		VisibleTo:          VisibilityFor(actor),
		RunID:              run.ID,
		BaselineID:         baselineID,
		BranchIDs:          branchIDs(run.Branches),
		InputVariants:      append([]string(nil), variants...),
		ModelVersion:       modelVersion,
		FailureDefinitions: append([]FailureDefinition(nil), failures...),
	}
	if err := service.store.Update(func(state *State) error {
		state.Runs = append(state.Runs, run)
		state.Archive = append(state.Archive, archive)
		return nil
	}); err != nil {
		return Run{}, err
	}
	created, _ := service.store.GetRun(run.ID)
	return created, nil
}

func (service *Service) GetRun(actor Actor, runID string) (Run, error) {
	if !actor.Can(PermissionRunsRead) {
		return Run{}, ErrForbidden
	}
	run, ok := service.store.GetRun(runID)
	if !ok {
		return Run{}, ErrNotFound
	}
	return run, nil
}

func (service *Service) ListRuns(actor Actor) ([]Run, error) {
	if !actor.Can(PermissionRunsRead) {
		return nil, ErrForbidden
	}
	return service.store.ListRuns(), nil
}

func (service *Service) Retry(actor Actor, runID string, request RetryRequest) (Run, error) {
	if !actor.Can(PermissionRunsRetry) {
		return Run{}, ErrForbidden
	}
	var result Run
	err := service.store.Update(func(state *State) error {
		runIndex := -1
		for index := range state.Runs {
			if state.Runs[index].ID == runID {
				runIndex = index
				break
			}
		}
		if runIndex < 0 {
			return ErrNotFound
		}
		run := &state.Runs[runIndex]
		requestedBranches := ensureSortedUnique(request.BranchIDs)
		selected := selectBranches(run, requestedBranches)
		if len(requestedBranches) > 0 && len(selected) < len(requestedBranches) {
			return ErrNotFound
		}
		if len(selected) == 0 {
			return ErrNoRetryable
		}
		ignored := ensureSortedUnique(request.IgnoreFailures)
		selectedIDs := make([]string, 0, len(selected))
		for _, branchIndex := range selected {
			branch := &run.Branches[branchIndex]
			selectedIDs = append(selectedIDs, branch.ID)
			attempt, snapshot := service.executeAttempt(
				run.ID, run.Baseline, *branch, len(branch.Attempts)+1, ignored,
			)
			branch.Attempts = append(branch.Attempts, attempt)
			branch.CurrentAttemptID = attempt.ID
			branch.Status = branchStatus(attempt)
			run.Snapshots = append(run.Snapshots, snapshot)
		}
		run.Status = computeRunStatus(run.Branches)
		run.UpdatedAt = service.now().UTC()
		archive := ArchiveRecord{
			ID:                 newID("arc"),
			Action:             "branch.retry",
			CreatedAt:          run.UpdatedAt,
			Actor:              actor,
			Permissions:        PermissionsFor(actor.Role),
			VisibleTo:          VisibilityFor(actor),
			RunID:              run.ID,
			BaselineID:         run.Baseline.ID,
			BranchIDs:          selectedIDs,
			InputVariants:      append([]string(nil), run.Baseline.Variants...),
			ModelVersion:       run.Baseline.ModelVersion,
			FailureDefinitions: append([]FailureDefinition(nil), run.Baseline.FailureDefinitions...),
			IgnoredFailures:    ignored,
		}
		state.Archive = append(state.Archive, archive)
		result = cloneRun(*run)
		return nil
	})
	return result, err
}

func (service *Service) RetryBranch(actor Actor, runID, branchID string, request RetryRequest) (Run, error) {
	request.BranchIDs = []string{branchID}
	return service.Retry(actor, runID, request)
}

func (service *Service) Archive(actor Actor) ([]ArchiveRecord, error) {
	return service.store.ArchiveRecords(actor)
}

func (service *Service) executeAttempt(
	runID string, baseline Baseline, branch Branch, number int, ignored []string,
) (Attempt, Snapshot) {
	started := service.now().UTC()
	attempt := Attempt{
		ID:              newID("att"),
		Number:          number,
		Status:          AttemptFailed,
		ProcessingState: ProcessingBlocked,
		StartedAt:       started,
		FinishedAt:      started,
		IgnoredFailures: append([]string(nil), ignored...),
	}
	attempt.SnapshotID = newID("snap")

	for _, failure := range baseline.FailureDefinitions {
		if containsString(ignored, failure.ID) {
			continue
		}
		if failure.Applies(baseline.Answer, branch.Variant) {
			attempt.Error = failure.Reason
			return attempt, snapshotFor(runID, baseline.ID, branch.ID, attempt)
		}
	}

	answer, err := MockGenerator{}.Generate(baseline.Answer, branch.Variant, baseline.Protected, baseline.ModelVersion)
	if err != nil {
		attempt.Error = err.Error()
		return attempt, snapshotFor(runID, baseline.ID, branch.ID, attempt)
	}
	attempt.Output = answer
	attempt.Validation = ValidateProtected(answer, baseline.Protected)
	if !attempt.Validation.OK {
		details := append([]string(nil), attempt.Validation.Missing...)
		details = append(details, attempt.Validation.Added...)
		attempt.Error = "protected fragments changed: " + strings.Join(details, ", ")
		return attempt, snapshotFor(runID, baseline.ID, branch.ID, attempt)
	}
	attempt.Status = AttemptSucceeded
	attempt.ProcessingState = ProcessingValidated
	attempt.FinishedAt = service.now().UTC()
	return attempt, snapshotFor(runID, baseline.ID, branch.ID, attempt)
}

func snapshotFor(runID, baselineID, branchID string, attempt Attempt) Snapshot {
	return Snapshot{
		ID:         attempt.SnapshotID,
		RunID:      runID,
		BaselineID: baselineID,
		BranchID:   branchID,
		AttemptID:  attempt.ID,
		At:         attempt.FinishedAt,
		Status:     attempt.Status,
		Output:     attempt.Output,
		Validation: cloneValidation(attempt.Validation),
		Error:      attempt.Error,
	}
}

func selectBranches(run *Run, requested []string) []int {
	if len(requested) > 0 {
		selected := make([]int, 0, len(requested))
		for _, branchID := range requested {
			for index := range run.Branches {
				if run.Branches[index].ID == branchID {
					selected = append(selected, index)
					break
				}
			}
		}
		return selected
	}
	selected := make([]int, 0, len(run.Branches))
	for index := range run.Branches {
		if run.Branches[index].Status == BranchFailed {
			selected = append(selected, index)
		}
	}
	return selected
}

func branchStatus(attempt Attempt) string {
	if attempt.Status == AttemptSucceeded {
		return BranchCompleted
	}
	return BranchFailed
}

func branchIDs(branches []Branch) []string {
	ids := make([]string, 0, len(branches))
	for _, branch := range branches {
		ids = append(ids, branch.ID)
	}
	return ids
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func runTitle(answer string) string {
	flat := strings.Join(strings.Fields(answer), " ")
	runes := []rune(flat)
	if len(runes) <= 42 {
		return runesToString(runes)
	}
	return runesToString(runes[:42]) + "..."
}

func runesToString(runes []rune) string {
	return string(runes)
}
