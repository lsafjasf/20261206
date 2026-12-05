package service

import (
	"fmt"
	"sort"

	"alertmerge/internal/domain"
	"alertmerge/internal/guard"
	"alertmerge/internal/store"
)

// RecoverTask 对单个任务执行恢复：先核对租约与权限，再记录独立恢复动作。
// 任一任务恢复都不会自动关闭案件或其他任务。
func (s *Service) RecoverTask(caseID, taskID, owner string) (RecoverResult, error) {
	reviewCase, ok := s.registry.Get(caseID)
	if !ok {
		return RecoverResult{}, fmt.Errorf("case %q not found", caseID)
	}
	task, ok := reviewCase.Tasks[taskID]
	if !ok {
		return RecoverResult{}, fmt.Errorf("task %q not found in case %q", taskID, caseID)
	}
	if reviewCase.Owner == "" {
		return RecoverResult{}, fmt.Errorf("case %q has no owner", caseID)
	}

	now := s.now()
	if err := s.guard.Check(owner, "task.recover", task.Resource); err != nil {
		denied, _ := guard.AsCheckError(err)
		_, recErr := s.registry.WithCase(caseID, func(c *domain.ReviewCase, id func(string) string) error {
			c.History = append(c.History, &domain.ExecRecord{
				ID:      id("rec"),
				CaseID:  caseID,
				TaskID:  taskID,
				Action:  "task.recover",
				Outcome: "denied",
				Detail:  denied.Reason,
				At:      now,
			})
			return nil
		})
		if recErr != nil {
			return RecoverResult{}, recErr
		}
		return RecoverResult{Denied: true, Reason: denied.Reason}, nil
	}

	updated, err := s.registry.WithCase(caseID, func(c *domain.ReviewCase, id func(string) string) error {
		target := c.Tasks[taskID]
		if target.Status != domain.TaskOpen {
			return fmt.Errorf("task %q already %s", taskID, target.Status)
		}
		target.Status = domain.TaskRecovered
		target.RecoveredAt = &now
		evidenceIDs := make([]string, 0, len(c.Evidence))
		for evID := range c.Evidence {
			evidenceIDs = append(evidenceIDs, evID)
		}
		sort.Strings(evidenceIDs)
		c.History = append(c.History, &domain.ExecRecord{
			ID:          id("rec"),
			CaseID:      caseID,
			TaskID:      taskID,
			Action:      "task.recover",
			Outcome:     "recovered",
			EvidenceIDs: evidenceIDs,
			Detail:      fmt.Sprintf("independent recovery by %s; other tasks left untouched", owner),
			At:          now,
		})
		return nil
	})
	if err != nil {
		return RecoverResult{}, err
	}
	return RecoverResult{Case: updated}, nil
}

// CloseTask 显式关闭单个任务并把关闭结果按批次持久化。
// 只有已恢复的任务允许关闭；关闭不会影响其他任务。
func (s *Service) CloseTask(caseID, taskID, closedBy, reason string) (*domain.ReviewCase, string, error) {
	reviewCase, ok := s.registry.Get(caseID)
	if !ok {
		return nil, "", fmt.Errorf("case %q not found", caseID)
	}
	task, ok := reviewCase.Tasks[taskID]
	if !ok {
		return nil, "", fmt.Errorf("task %q not found in case %q", taskID, caseID)
	}
	if task.Status != domain.TaskRecovered {
		return nil, "", fmt.Errorf("task %q is %s, only recovered tasks can be closed", taskID, task.Status)
	}

	now := s.now()
	batchID, err := s.store.Flush(store.Pending{
		Closures: []domain.ClosureRecord{{
			CaseID:   caseID,
			TaskID:   taskID,
			Result:   "closed",
			Reason:   reason,
			ClosedBy: closedBy,
			ClosedAt: now,
		}},
	})
	if err != nil {
		return nil, "", err
	}
	updated, err := s.registry.WithCase(caseID, func(c *domain.ReviewCase, id func(string) string) error {
		target := c.Tasks[taskID]
		target.Status = domain.TaskClosed
		target.ClosedAt = &now
		c.History = append(c.History, &domain.ExecRecord{
			ID:      id("rec"),
			CaseID:  caseID,
			TaskID:  taskID,
			Action:  "task.close",
			Outcome: "closed",
			Detail:  fmt.Sprintf("batch %s closed by %s: %s", batchID, closedBy, reason),
			At:      now,
		})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return updated, batchID, nil
}

func sortedTaskIDs(tasks map[string]*domain.TaskRecord) []string {
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
