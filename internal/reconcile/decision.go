package reconcile

import (
	"context"

	"reconcile/internal/domain"
)

// DecisionRequest 是人工裁决请求。
type DecisionRequest struct {
	ConflictID string
	Decision   domain.Decision
	Operator   string
	Note       string
}

// Decide 对冲突执行人工裁决，并按版本追加补偿记录。
func (s *Service) Decide(ctx context.Context, req DecisionRequest) (domain.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, conflict, err := s.findConflictLocked(req.ConflictID)
	if err != nil {
		return domain.Task{}, err
	}

	now := s.now()
	switch req.Decision {
	case domain.DecisionCompensate:
		if err := s.appendCompensationLocked(task, conflict, req, domain.CompDone,
			"compensation executed to roll back external side effect"); err != nil {
			return domain.Task{}, err
		}
		task.Status = domain.StatusReconciled
		task.Reconciled = true

	case domain.DecisionTrustLocal:
		if err := s.appendCompensationLocked(task, conflict, req, domain.CompDone,
			"no external change; local result accepted as truth"); err != nil {
			return domain.Task{}, err
		}
		task.Status = domain.StatusReconciled
		task.Reconciled = true

	case domain.DecisionReplayRemote:
		nextRun := task.CurrentRun + 1
		task.CurrentRun = nextRun
		task.Status = domain.StatusPending
		task.Reconciled = false
		task.ConflictID = ""
		task.Snapshots = append(task.Snapshots, domain.Snapshot{
			Run:        nextRun,
			Status:     domain.StatusPending,
			Note:       "manual replay to external system under new run number",
			RecordedAt: now,
		})
		status, err := s.ext.Submit(ctx, task.RequestID, task.IdempotencyKey, nextRun)
		if err != nil {
			task.Snapshots = append(task.Snapshots, domain.Snapshot{
				Run:        nextRun,
				Status:     domain.StatusPending,
				Note:       "replay submit failed: " + err.Error(),
				RecordedAt: s.now(),
			})
			_ = s.store.PutTask(task)
			return domain.Task{}, err
		}
		if err := s.store.PutExternal(&domain.ExternalRecord{
			RequestID:      task.RequestID,
			IdempotencyKey: task.IdempotencyKey,
			Status:         status,
			Run:            nextRun,
			UpdatedAt:      s.now(),
		}); err != nil {
			return domain.Task{}, err
		}

	default:
		return domain.Task{}, ErrInvalidDecision
	}

	conflict.Decision = req.Decision
	conflict.DecidedBy = req.Operator
	conflict.DecidedAt = &now
	conflict.Note = req.Note
	if err := s.rewriteConflictLocked(conflict); err != nil {
		return domain.Task{}, err
	}

	task.UpdatedAt = now
	task.Snapshots = append(task.Snapshots, domain.Snapshot{
		Run:        task.CurrentRun,
		Status:     task.Status,
		Note:       "manual decision applied: " + string(req.Decision),
		RecordedAt: now,
	})
	if err := s.store.PutTask(task); err != nil {
		return domain.Task{}, err
	}
	return *task, nil
}

func (s *Service) findConflictLocked(conflictID string) (*domain.Task, *domain.ConflictRecord, error) {
	tasks := s.store.ListTasks()
	for i := range tasks {
		t := tasks[i]
		if t.ConflictID != conflictID {
			continue
		}
		records, err := s.conflict.List(t.Version, "conflicts")
		if err != nil {
			return nil, nil, err
		}
		for j := range records {
			if records[j].ConflictID == conflictID {
				return &t, &records[j], nil
			}
		}
	}
	return nil, nil, ErrConflictNotFound
}

func (s *Service) appendCompensationLocked(task *domain.Task, conflict *domain.ConflictRecord,
	req DecisionRequest, result domain.CompensationResult, detail string) error {

	record := domain.CompensationRecord{
		CompensationID: s.idGen("comp"),
		ConflictID:     conflict.ConflictID,
		TaskID:         task.TaskID,
		Version:        task.Version,
		Decision:       req.Decision,
		Result:         result,
		Detail:         detail,
		CreatedAt:      s.now(),
	}
	return s.comp.Append(task.Version, "compensations", record)
}

func (s *Service) rewriteConflictLocked(updated *domain.ConflictRecord) error {
	records, err := s.conflict.List(updated.Version, "conflicts")
	if err != nil {
		return err
	}
	for i := range records {
		if records[i].ConflictID == updated.ConflictID {
			records[i] = *updated
			return s.conflict.Replace(updated.Version, "conflicts", records)
		}
	}
	return ErrConflictNotFound
}
