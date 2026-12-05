package service

import (
	"fmt"
	"time"

	"alertmerge/internal/domain"
	"alertmerge/internal/guard"
	"alertmerge/internal/merger"
	"alertmerge/internal/store"
)

// Service 编排合并、守卫核对与批次持久化。
type Service struct {
	registry *merger.Registry
	guard    *guard.Guard
	store    *store.Store
	now      func() time.Time
	recSeq   int64
}

func New(registry *merger.Registry, gd *guard.Guard, st *store.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{registry: registry, guard: gd, store: st, now: now}
}

// IngestResult 汇总一次告警摄入的结果。
type IngestResult struct {
	Case        *domain.ReviewCase
	CaseCreated bool
	TaskCreated bool
}

// IngestAlert 摄入单条告警并完成合并。
func (s *Service) IngestAlert(alert domain.Alert) IngestResult {
	reviewCase, caseCreated, taskCreated := s.registry.Ingest(alert)
	return IngestResult{Case: reviewCase, CaseCreated: caseCreated, TaskCreated: taskCreated}
}

// IngestAlerts 从本地 mock 批量摄入重复告警。
func (s *Service) IngestAlerts(alerts []domain.Alert) []IngestResult {
	results := make([]IngestResult, 0, len(alerts))
	for _, alert := range alerts {
		results = append(results, s.IngestAlert(alert))
	}
	return results
}

// NotifyCase 为案件下每个受影响任务分别生成通知，并按一个批次持久化。
func (s *Service) NotifyCase(caseID, channel string) (*domain.ReviewCase, string, error) {
	reviewCase, ok := s.registry.Get(caseID)
	if !ok {
		return nil, "", fmt.Errorf("case %q not found", caseID)
	}

	pending := store.Pending{Notifications: make([]domain.NotificationRecord, 0, len(reviewCase.Tasks))}
	taskIDs := sortedTaskIDs(reviewCase.Tasks)
	for _, taskID := range taskIDs {
		pending.Notifications = append(pending.Notifications, domain.NotificationRecord{
			CaseID:    caseID,
			TaskID:    taskID,
			Channel:   channel,
			Message:   fmt.Sprintf("review %s requires action for task %s", caseID, taskID),
			CreatedAt: s.now(),
		})
	}

	batchID, err := s.store.Flush(pending)
	if err != nil {
		return nil, "", err
	}
	updated, err := s.registry.WithCase(caseID, func(c *domain.ReviewCase, id func(string) string) error {
		c.Notified = true
		c.History = append(c.History, &domain.ExecRecord{
			ID:      id("rec"),
			CaseID:  caseID,
			Action:  "notify.dispatch",
			Outcome: "persisted",
			Detail:  fmt.Sprintf("batch %s via %s for %d tasks", batchID, channel, len(pending.Notifications)),
			At:      s.now(),
		})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return updated, batchID, nil
}

// AssignOwner 指派负责人：先核对权限，再按批次持久化。
func (s *Service) AssignOwner(caseID, owner, assignedBy string) (*domain.ReviewCase, string, error) {
	if err := s.guard.Authorize(owner, "case.own"); err != nil {
		return nil, "", err
	}
	batchID, err := s.store.Flush(store.Pending{
		Owners: []domain.OwnerRecord{{
			CaseID: caseID, Owner: owner, AssignedBy: assignedBy, AssignedAt: s.now(),
		}},
	})
	if err != nil {
		return nil, "", err
	}
	updated, err := s.registry.WithCase(caseID, func(c *domain.ReviewCase, id func(string) string) error {
		c.Owner = owner
		c.History = append(c.History, &domain.ExecRecord{
			ID:      id("rec"),
			CaseID:  caseID,
			Action:  "owner.assign",
			Outcome: "persisted",
			Detail:  fmt.Sprintf("batch %s owner %s by %s", batchID, owner, assignedBy),
			At:      s.now(),
		})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return updated, batchID, nil
}

// RecoverResult 表示单个任务的恢复结果。
type RecoverResult struct {
	Case   *domain.ReviewCase
	Denied bool
	Reason string
}
