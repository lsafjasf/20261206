package guard

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"runtimeguard/internal/domain"
)

const (
	planActive       = "active"
	planNeedsRecheck = "needs_reconfirmation"
	planCompleted    = "completed"
)

// CreatePlan creates an executable plan only when the write gate is open and
// every required capability is currently available.
func (e *Engine) CreatePlan(caller, name string, inputs []domain.Step) (domain.Plan, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Plan{}, fmt.Errorf("%w: caller is required", ErrInvalidRequest)
	}
	if len(inputs) == 0 {
		return domain.Plan{}, fmt.Errorf("%w: at least one step is required", ErrInvalidRequest)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	if _, err := e.scanLocked(now); err != nil {
		return domain.Plan{}, err
	}
	if gate := e.gateLocked(); gate.Paused {
		err := ErrWritePaused
		_ = e.recordFailureLocked(caller, "plan.create", "paused", err, "", "", "")
		return domain.Plan{}, err
	}

	seen := map[string]bool{}
	steps := make([]domain.Step, 0, len(inputs))
	for i, input := range inputs {
		step := input
		step.ID = strings.TrimSpace(step.ID)
		if step.ID == "" {
			step.ID = fmt.Sprintf("step-%d", i+1)
		}
		if seen[step.ID] {
			err := fmt.Errorf("%w: duplicate step id %q", ErrInvalidRequest, step.ID)
			_ = e.recordFailureLocked(caller, "plan.create", "rejected", err, "", step.ID, "")
			return domain.Plan{}, err
		}
		seen[step.ID] = true
		if step.Action == "" {
			step.Action = step.ID
		}
		for _, id := range step.RequiredCapabilities {
			cap, ok := e.provider.Get(id)
			if !ok {
				err := &UnavailableError{CapabilityID: id, Reason: "not present"}
				_ = e.recordFailureLocked(caller, "plan.create", "rejected", err, "", step.ID, id)
				return domain.Plan{}, err
			}
			if !cap.Available(now) {
				err := &UnavailableError{CapabilityID: id,
					Reason: "delayed until " + cap.AvailableAt.Format(time.RFC3339)}
				_ = e.recordFailureLocked(caller, "plan.create", "rejected", err, "", step.ID, id)
				return domain.Plan{}, err
			}
		}
		step.Status = domain.StepPending
		step.NeedsReconfirmation = false
		step.Reconfirmation = nil
		step.PreviousStatus = ""
		step.Result = nil
		step.CreatedAt = now.UTC()
		step.UpdatedAt = now.UTC()
		steps = append(steps, step)
	}

	planID, next := nextID("plan", e.nextPlan)
	e.nextPlan = next
	plan := domain.Plan{
		ID: planID, Caller: caller, Name: strings.TrimSpace(name),
		Status: planActive, Steps: steps, CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	e.plans[plan.ID] = &plan
	if err := e.persistLocked(now); err != nil {
		delete(e.plans, plan.ID)
		return domain.Plan{}, err
	}
	return plan.Clone(), nil
}

// ExecuteStep runs one pending step. Any unresolved change or unavailable
// capability turns the call into a recorded failure without a side effect.
func (e *Engine) ExecuteStep(planID, stepID, caller string) (domain.StepResult, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.StepResult{}, fmt.Errorf("%w: caller is required", ErrInvalidRequest)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	if _, err := e.scanLocked(now); err != nil {
		return domain.StepResult{}, err
	}
	if gate := e.gateLocked(); gate.Paused {
		_ = e.recordFailureLocked(caller, "step.execute", "paused", ErrWritePaused, planID, stepID, "")
		return domain.StepResult{}, ErrWritePaused
	}
	plan, ok := e.plans[planID]
	if !ok {
		return domain.StepResult{}, fmt.Errorf("%w: plan %s", ErrNotFound, planID)
	}
	step := findStep(plan, stepID)
	if step == nil {
		return domain.StepResult{}, fmt.Errorf("%w: step %s", ErrNotFound, stepID)
	}
	if step.HasReconfirmation() {
		err := fmt.Errorf("%w: step %s still needs re-confirmation", ErrConflict, stepID)
		_ = e.recordFailureLocked(caller, "step.execute", "rejected", err, planID, stepID, "")
		return domain.StepResult{}, err
	}
	if step.Status == domain.StepCompleted {
		return domain.StepResult{}, fmt.Errorf("%w: step %s already completed", ErrConflict, stepID)
	}

	digests := make(map[string]string, len(step.RequiredCapabilities))
	for _, id := range step.RequiredCapabilities {
		cap, found := e.provider.Get(id)
		if !found || !cap.Available(now) {
			reason := "not present"
			if found {
				reason = "delayed until " + cap.AvailableAt.Format(time.RFC3339)
			}
			err := &UnavailableError{CapabilityID: id, Reason: reason}
			_ = e.recordFailureLocked(caller, "step.execute", "rejected", err, planID, stepID, id)
			return domain.StepResult{}, err
		}
		digests[id] = cap.Digest()
	}

	original := plan.Clone()
	result := domain.StepResult{
		Output: fmt.Sprintf("step %s completed action %q", step.ID, step.Action),
		Caller: caller, CapabilityDigests: digests, ExecutedAt: now.UTC(),
	}
	step.Status = domain.StepCompleted
	step.PreviousStatus = ""
	step.Result = &result
	step.UpdatedAt = now.UTC()
	plan.UpdatedAt = now.UTC()
	e.recalculatePlanLocked(plan)
	if err := e.persistLocked(now); err != nil {
		e.plans[plan.ID] = &original
		return domain.StepResult{}, err
	}
	return result, nil
}

// ApproveChange manually releases one active change. Approval clears only the
// step reasons attached to that change; remaining anomalies keep the gate shut.
func (e *Engine) ApproveChange(changeID, caller, note string) (domain.Change, domain.Batch, error) {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return domain.Change{}, domain.Batch{}, fmt.Errorf("%w: caller is required", ErrInvalidRequest)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	if _, err := e.scanLocked(now); err != nil {
		return domain.Change{}, domain.Batch{}, err
	}
	change, ok := e.changes[changeID]
	if !ok {
		return domain.Change{}, domain.Batch{}, fmt.Errorf("%w: change %s", ErrNotFound, changeID)
	}
	if change.Confirmed {
		return domain.Change{}, domain.Batch{}, fmt.Errorf("%w: change %s already confirmed", ErrConflict, changeID)
	}
	confirmedAt := now.UTC()
	change.Confirmed = true
	change.ConfirmedBy = caller
	change.ConfirmedAt = &confirmedAt
	change.ConfirmationNote = strings.TrimSpace(note)
	change.LastSeenAt = confirmedAt
	e.clearReconfirmationLocked(changeID)

	gate := e.gateLocked()
	approval := domain.Approval{
		ChangeID: changeID, Caller: caller, Note: strings.TrimSpace(note), At: confirmedAt,
	}
	batch := e.store.NewBatch("manual_approval", caller, now, gate)
	batch.Changes = []domain.Change{change.Clone()}
	batch.Approvals = []domain.Approval{approval}
	if err := e.store.AppendBatch(batch); err != nil {
		return domain.Change{}, domain.Batch{}, err
	}
	if err := e.persistLocked(now); err != nil {
		return domain.Change{}, domain.Batch{}, err
	}
	return change.Clone(), batch, nil
}

// Plans returns all plans, including steps still flagged as anomalous.
func (e *Engine) Plans() []domain.Plan {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]domain.Plan, 0, len(e.plans))
	for _, plan := range e.plans {
		out = append(out, plan.Clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Plan returns one plan without filtering stale steps or old results.
func (e *Engine) Plan(id string) (domain.Plan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	plan, ok := e.plans[id]
	if !ok {
		return domain.Plan{}, os.ErrNotExist
	}
	return plan.Clone(), nil
}

func (e *Engine) markAffectedStepsLocked(change domain.Change, now time.Time) ([]domain.OldResult, []string) {
	if !change.InvalidatesSteps() {
		return nil, nil
	}
	oldResults := make([]domain.OldResult, 0)
	marked := make([]string, 0)
	for _, plan := range e.plans {
		for i := range plan.Steps {
			step := &plan.Steps[i]
			if !requires(step.RequiredCapabilities, change.CapabilityID) {
				continue
			}
			if hasReconfirmation(step.Reconfirmation, change.ID) {
				continue
			}
			reason := fmt.Sprintf("%s: %s", change.Kind, change.Reason)
			step.Reconfirmation = append(step.Reconfirmation, domain.Reconfirmation{
				ChangeID: change.ID, Reason: reason, MarkedAt: now.UTC(),
			})
			step.NeedsReconfirmation = true
			if step.Status != domain.StepCompleted {
				if step.Status != domain.StepNeedsReconfirmation {
					step.PreviousStatus = step.Status
				}
				step.Status = domain.StepNeedsReconfirmation
			}
			step.UpdatedAt = now.UTC()
			if step.Result != nil {
				oldResults = append(oldResults, domain.OldResult{
					PlanID: plan.ID, StepID: step.ID, ChangeID: change.ID,
					Status: step.Status, Result: step.Result.Clone(), SavedAt: now.UTC(),
				})
			}
			marked = append(marked, plan.ID+"/"+step.ID)
		}
		e.recalculatePlanLocked(plan)
	}
	return oldResults, marked
}

func (e *Engine) clearReconfirmationLocked(changeID string) {
	for _, plan := range e.plans {
		for i := range plan.Steps {
			step := &plan.Steps[i]
			kept := step.Reconfirmation[:0]
			for _, reason := range step.Reconfirmation {
				if reason.ChangeID != changeID {
					kept = append(kept, reason)
				}
			}
			step.Reconfirmation = kept
			step.NeedsReconfirmation = len(kept) > 0
			if step.Status == domain.StepNeedsReconfirmation && len(kept) == 0 {
				step.Status = step.PreviousStatus
				step.PreviousStatus = ""
				if step.Status == "" {
					step.Status = domain.StepPending
				}
			}
		}
		e.recalculatePlanLocked(plan)
	}
}

func (e *Engine) recalculatePlanLocked(plan *domain.Plan) {
	if len(plan.ReconfirmationStepIDs()) > 0 {
		plan.Status = planNeedsRecheck
		return
	}
	allDone := len(plan.Steps) > 0
	for _, step := range plan.Steps {
		if step.Status != domain.StepCompleted {
			allDone = false
			break
		}
	}
	if allDone {
		plan.Status = planCompleted
	} else {
		plan.Status = planActive
	}
}

func (e *Engine) recordFailureLocked(caller, operation, status string, err error,
	planID, stepID, capabilityID string) error {
	failure := domain.Failure{
		At: e.now().UTC(), Caller: caller, Operation: operation, Status: status,
		Error: err.Error(), PlanID: planID, StepID: stepID, CapabilityID: capabilityID,
	}
	return e.store.AppendFailures([]domain.Failure{failure})
}

func findStep(plan *domain.Plan, id string) *domain.Step {
	for i := range plan.Steps {
		if plan.Steps[i].ID == id {
			return &plan.Steps[i]
		}
	}
	return nil
}

func requires(required []string, id string) bool {
	for _, candidate := range required {
		if candidate == id {
			return true
		}
	}
	return false
}

func hasReconfirmation(reasons []domain.Reconfirmation, changeID string) bool {
	for _, reason := range reasons {
		if reason.ChangeID == changeID {
			return true
		}
	}
	return false
}

// Batches returns the immutable batch index.
func (e *Engine) Batches() ([]domain.BatchSummary, error) {
	return e.store.ListBatches()
}

// Batch returns a single immutable batch.
func (e *Engine) Batch(id string) (domain.Batch, error) {
	batch, err := e.store.GetBatch(id)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Batch{}, ErrNotFound
	}
	return batch, err
}

// Failures returns retained rejected or failed operations.
func (e *Engine) Failures(caller string) ([]domain.Failure, error) {
	return e.store.ListFailures(caller)
}
