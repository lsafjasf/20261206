package reconcile

import (
	"context"
	"errors"

	"reconcile/internal/domain"
	"reconcile/internal/external"
)

// ReconcileReport 是一次对账的结论，供接口并列展示任务状态与真实结果。
type ReconcileReport struct {
	TaskID      string                 `json:"task_id"`
	Version     string                 `json:"version"`
	LocalStatus domain.TaskStatus      `json:"local_status"`
	External    domain.ExternalRecord  `json:"external_record"`
	Result      domain.ReconcileResult `json:"result"`
	ConflictID  string                 `json:"conflict_id,omitempty"`
	Reconciled  bool                   `json:"reconciled"`
}

// Reconcile 主动按请求标识与幂等键拉取外部真实记录并对账。
func (s *Service) Reconcile(ctx context.Context, taskID string) (ReconcileReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, err := s.store.GetTask(taskID)
	if err != nil {
		return ReconcileReport{}, err
	}

	rec, err := s.ext.Query(ctx, task.RequestID, task.IdempotencyKey)
	if err == nil {
		_ = s.store.PutExternal(&rec)
	} else if !errors.Is(err, external.ErrNotFound) {
		return ReconcileReport{}, err
	}

	if err := s.reconcileLocked(taskID); err != nil {
		return ReconcileReport{}, err
	}
	return s.buildReportLocked(taskID)
}

// reconcileLocked 执行对账状态机，调用方必须持有 s.mu。
func (s *Service) reconcileLocked(taskID string) error {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return err
	}
	if task.Reconciled {
		return nil
	}

	rec, err := s.store.GetExternal(task.RequestID, task.IdempotencyKey)
	if err != nil {
		// 外部查无记录而本地仍处理中：保持原状，等待后续回包或再次对账。
		return nil
	}

	now := s.now()
	switch {
	case task.Status == domain.StatusConflict || task.ConflictID != "":
		// 已登记冲突（含重放后等待再次裁决的任务）：只保留快照，不重复登记。
		return nil

	case rec.Run < task.CurrentRun:
		// 外部镜像属于更早的运行编号（例如重放前的失败记录），
		// 新一轮结果尚未到达，不能用陈旧记录对当前运行报冲突。
		return nil

	case rec.Status == domain.ExtSuccess:
		// 外部成功而本地尚未记录成功：只补写状态，绝不重复提交。
		if !task.Reconciled {
			task.Status = domain.StatusReconciled
			task.Reconciled = true
			task.Snapshots = append(task.Snapshots, domain.Snapshot{
				Run:        task.CurrentRun,
				Status:     domain.StatusReconciled,
				Note:       "external success confirmed; local state backfilled without resubmission",
				RecordedAt: now,
			})
			task.UpdatedAt = now
			return s.store.PutTask(task)
		}

	case rec.Status == domain.ExtFailed:
		return s.raiseConflictLocked(task, rec, domain.ConflictDiverged,
			"external reports failure while local task has not recorded a failure")

	case rec.Status == domain.ExtPending:
		// 外部仍在处理：本地若已提前进入终态属于本地领先冲突，否则继续等待。
		if task.Status == domain.StatusReconciled {
			return s.raiseConflictLocked(task, rec, domain.ConflictLocalAhead,
				"local already reconciled but external record is still pending")
		}
	}
	return nil
}

func (s *Service) raiseConflictLocked(task *domain.Task, rec *domain.ExternalRecord,
	kind domain.ConflictType, note string) error {

	now := s.now()
	conflict := domain.ConflictRecord{
		ConflictID:     s.idGen("conflict"),
		TaskID:         task.TaskID,
		Version:        task.Version,
		RequestID:      task.RequestID,
		IdempotencyKey: task.IdempotencyKey,
		LocalStatus:    task.Status,
		ExternalStatus: rec.Status,
		ConflictType:   kind,
		Note:           note,
		CreatedAt:      now,
	}
	if err := s.conflict.Append(task.Version, "conflicts", conflict); err != nil {
		return err
	}
	task.Status = domain.StatusConflict
	task.ConflictID = conflict.ConflictID
	task.UpdatedAt = now
	task.Snapshots = append(task.Snapshots, domain.Snapshot{
		Run:        task.CurrentRun,
		Status:     domain.StatusConflict,
		Note:       "conflict raised: " + string(kind),
		RecordedAt: now,
	})
	return s.store.PutTask(task)
}

func (s *Service) buildReportLocked(taskID string) (ReconcileReport, error) {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return ReconcileReport{}, err
	}
	rec, err := s.store.GetExternal(task.RequestID, task.IdempotencyKey)
	if err != nil {
		rec = &domain.ExternalRecord{
			RequestID:      task.RequestID,
			IdempotencyKey: task.IdempotencyKey,
			Status:         domain.ExtPending,
			Run:            task.CurrentRun,
		}
	}
	result := domain.ReconNoOp
	switch {
	case task.Reconciled:
		result = domain.ReconBackfilled
	case task.Status == domain.StatusConflict:
		result = domain.ReconConflict
	}
	return ReconcileReport{
		TaskID:      task.TaskID,
		Version:     task.Version,
		LocalStatus: task.Status,
		External:    *rec,
		Result:      result,
		ConflictID:  task.ConflictID,
		Reconciled:  task.Reconciled,
	}, nil
}
