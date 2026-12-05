package reconcile

import (
	"context"

	"reconcile/internal/domain"
)

// HandleCallback 处理外部回包。重复回包不改变真实结果，
// 但每次都以独立快照保留运行编号、处理状态与到达时间。
func (s *Service) HandleCallback(ctx context.Context, event domain.CallbackEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.store.FindTaskByIdempotency(event.IdempotencyKey)
	if !ok {
		return ErrTaskNotFound
	}

	now := s.now()
	task.CurrentRun = event.Run

	// 始终保留回包到达的历史快照，重复回包也不丢弃。
	task.Snapshots = append(task.Snapshots, domain.Snapshot{
		Run:        event.Run,
		Status:     task.Status,
		Note:       "callback received: " + string(event.Status),
		RecordedAt: now,
	})

	// 同步外部真实结果镜像。
	rec, err := s.store.GetExternal(event.RequestID, event.IdempotencyKey)
	if err != nil {
		rec = &domain.ExternalRecord{
			RequestID:      event.RequestID,
			IdempotencyKey: event.IdempotencyKey,
			Run:            event.Run,
		}
	}
	rec.Status = event.Status
	rec.Run = event.Run
	rec.CallbackCount++
	rec.UpdatedAt = now
	if err := s.store.PutExternal(rec); err != nil {
		return err
	}

	// 首次有效回包推进本地状态；重复回包不重复推进。
	if task.Status == domain.StatusPending {
		task.Status = domain.StatusCallbackDone
		task.Snapshots = append(task.Snapshots, domain.Snapshot{
			Run:        event.Run,
			Status:     domain.StatusCallbackDone,
			Note:       "first effective callback applied; duplicates retained as snapshots only",
			RecordedAt: now,
		})
	}
	task.UpdatedAt = now
	if err := s.store.PutTask(task); err != nil {
		return err
	}

	// 回包后立即对账，使本地状态与外部真实结果收敛。
	return s.reconcileLocked(task.TaskID)
}
