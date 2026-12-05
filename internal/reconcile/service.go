package reconcile

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"reconcile/internal/domain"
	"reconcile/internal/external"
	"reconcile/internal/recjournal"
	"reconcile/internal/store"
)

var (
	ErrDuplicateSubmission = errors.New("duplicate submission blocked before reconciliation")
	ErrConflictPending     = errors.New("conflict is awaiting manual decision")
	ErrInvalidDecision     = errors.New("invalid decision")
	ErrConflictNotFound    = errors.New("conflict not found")
)

// IDGenerator 生成任务、冲突、补偿记录标识。
type IDGenerator func(prefix string) string

// Service 编排本地任务、外部系统与版本化 JSON 日志。
type Service struct {
	mu       sync.Mutex
	store    *store.Store
	ext      external.Submitter
	conflict *recjournal.Journal[domain.ConflictRecord]
	comp     *recjournal.Journal[domain.CompensationRecord]
	now      func() time.Time
	idGen    IDGenerator
}

func NewService(
	st *store.Store,
	ext external.Submitter,
	conflictJournal *recjournal.Journal[domain.ConflictRecord],
	compJournal *recjournal.Journal[domain.CompensationRecord],
	idGen IDGenerator,
) *Service {
	return &Service{
		store:    st,
		ext:      ext,
		conflict: conflictJournal,
		comp:     compJournal,
		now:      time.Now,
		idGen:    idGen,
	}
}

// SetExternal 在构造后注入外部系统（解决服务与回包端点的装配循环）。
func (s *Service) SetExternal(ext external.Submitter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ext = ext
}

// SubmitRequest 是一次任务提交请求。
type SubmitRequest struct {
	RequestID      string
	IdempotencyKey string
	Version        string
}

// SubmitResult 返回提交结论与任务当前状态。
type SubmitResult struct {
	Task   domain.Task
	Replay bool // 命中已对账任务，幂等回放而非重新提交
}

// Submit 在对账前阻止重复提交；已对账任务允许幂等回放。
func (s *Service) Submit(ctx context.Context, req SubmitRequest) (SubmitResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.store.FindTaskByIdempotency(req.IdempotencyKey); ok {
		switch {
		case existing.Status == domain.StatusConflict:
			return SubmitResult{Task: *existing}, ErrConflictPending
		case existing.Reconciled:
			// 已完成对账：不重复提交外部系统，直接回放本地结果。
			return SubmitResult{Task: *existing, Replay: true}, nil
		default:
			// 对账前禁止重复提交。
			return SubmitResult{Task: *existing}, ErrDuplicateSubmission
		}
	}

	now := s.now()
	task := &domain.Task{
		TaskID:         s.idGen("task"),
		RequestID:      req.RequestID,
		IdempotencyKey: req.IdempotencyKey,
		Version:        req.Version,
		Status:         domain.StatusPending,
		CurrentRun:     1,
		Reconciled:     false,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	task.Snapshots = append(task.Snapshots, domain.Snapshot{
		Run:        1,
		Status:     domain.StatusPending,
		Note:       "task created, submitting to external system (run 1)",
		RecordedAt: now,
	})

	extStatus, err := s.ext.Submit(ctx, req.RequestID, req.IdempotencyKey, 1)
	if err != nil {
		// 本地提交失败：记录失败快照后返回错误，不做任何重试性重复提交。
		task.Status = domain.StatusPending
		task.Snapshots = append(task.Snapshots, domain.Snapshot{
			Run:        1,
			Status:     domain.StatusPending,
			Note:       "external submit failed locally: " + err.Error(),
			RecordedAt: s.now(),
		})
		task.UpdatedAt = s.now()
		_ = s.store.PutTask(task)
		return SubmitResult{Task: *task}, fmt.Errorf("submit to external: %w", err)
	}

	if err := s.store.PutExternal(&domain.ExternalRecord{
		RequestID:      req.RequestID,
		IdempotencyKey: req.IdempotencyKey,
		Status:         extStatus,
		Run:            1,
		UpdatedAt:      s.now(),
	}); err != nil {
		return SubmitResult{}, err
	}
	if err := s.store.PutTask(task); err != nil {
		return SubmitResult{}, err
	}
	return SubmitResult{Task: *task}, nil
}
