package reconcile

import (
	"context"

	"reconcile/internal/domain"
)

// LookupExternal 返回本地镜像的外部真实记录。
func (s *Service) LookupExternal(requestID, idemKey string) (domain.ExternalRecord, error) {
	rec, err := s.store.GetExternal(requestID, idemKey)
	if err != nil {
		return domain.ExternalRecord{}, err
	}
	return *rec, nil
}

// GetTask 返回任务快照（含完整历史）。
func (s *Service) GetTask(taskID string) (domain.Task, error) {
	t, err := s.store.GetTask(taskID)
	if err != nil {
		return domain.Task{}, err
	}
	return *t, nil
}

// ListTasks 返回全部本地任务。
func (s *Service) ListTasks() []domain.Task {
	return s.store.ListTasks()
}

// ListConflicts 按版本返回冲突与裁决记录；version 为空时汇总全部版本。
func (s *Service) ListConflicts(version string) (map[string][]domain.ConflictRecord, error) {
	if version == "" {
		return s.conflict.ListAll("conflicts")
	}
	records, err := s.conflict.List(version, "conflicts")
	if err != nil {
		return nil, err
	}
	return map[string][]domain.ConflictRecord{version: records}, nil
}

// ListCompensations 按版本返回补偿记录；version 为空时汇总全部版本。
func (s *Service) ListCompensations(version string) (map[string][]domain.CompensationRecord, error) {
	if version == "" {
		return s.comp.ListAll("compensations")
	}
	records, err := s.comp.List(version, "compensations")
	if err != nil {
		return nil, err
	}
	return map[string][]domain.CompensationRecord{version: records}, nil
}

// Sweep 对所有未对账任务执行一次对账，返回每份对账报告。
func (s *Service) Sweep(ctx context.Context) ([]ReconcileReport, error) {
	s.mu.Lock()
	tasks := s.store.ListTasks()
	s.mu.Unlock()

	reports := make([]ReconcileReport, 0, len(tasks))
	for _, t := range tasks {
		if t.Reconciled && t.Status != domain.StatusConflict {
			continue
		}
		report, err := s.Reconcile(ctx, t.TaskID)
		if err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, nil
}
