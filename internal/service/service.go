// Package service 实现待确认问题的保留、分段受理、超时、版本与差异管理。
package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"pendingq/internal/model"
	"pendingq/internal/store"
)

var (
	ErrNotFound     = errors.New("task or question not found")
	ErrVersionStale = errors.New("stale task version")
	ErrInvalidInput = errors.New("invalid intake segment")
)

const (
	OutcomeAccepted  = "accepted"
	OutcomeCompeting = "competing"
	OutcomeRejected  = "rejected"

	DiffVague      = "vague"
	DiffConflict   = "conflict"
	DiffClarifying = "clarifying"
	DiffResolved   = "resolved"

	TargetQuestionKey = "question_key"
	TargetTag         = "tag"

	DefaultTimeoutSeconds = 24 * 60 * 60
)

// Clock 便于测试超时逻辑。
type Clock func() time.Time

// Service 在内存中维护全部状态并同步落盘为 JSON 文件。
type Service struct {
	mu        sync.Mutex
	store     *store.Store
	now       Clock
	seq       uint64
	tasks     map[string]*model.Task
	plans     map[string]*model.Plan
	questions map[string]*model.Question
	batches   map[string]*model.Batch
	diffs     map[string]*model.Divergence
	evidence  map[string]*model.Evidence
}

func New(st *store.Store, clock Clock) (*Service, error) {
	if clock == nil {
		clock = time.Now
	}
	s := &Service{
		store:     st,
		now:       clock,
		tasks:     map[string]*model.Task{},
		plans:     map[string]*model.Plan{},
		questions: map[string]*model.Question{},
		batches:   map[string]*model.Batch{},
		diffs:     map[string]*model.Divergence{},
		evidence:  map[string]*model.Evidence{},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) load() error {
	tasks, err := store.LoadFile[model.Task](s.store, "tasks.json")
	if err != nil {
		return err
	}
	for i := range tasks {
		s.tasks[tasks[i].ID] = &tasks[i]
	}
	plans, err := store.LoadFile[model.Plan](s.store, "plans.json")
	if err != nil {
		return err
	}
	for i := range plans {
		s.plans[plans[i].ID] = &plans[i]
	}
	questions, err := store.LoadFile[model.Question](s.store, "questions.json")
	if err != nil {
		return err
	}
	// keepQuestions 在重写 questions.json 前的占位，确保问题引用完整。
	for i := range questions {
		s.questions[questions[i].ID] = &questions[i]
	}
	batches, err := store.LoadFile[model.Batch](s.store, "batches.json")
	if err != nil {
		return err
	}
	for i := range batches {
		s.batches[batches[i].ID] = &batches[i]
	}
	diffs, err := store.LoadFile[model.Divergence](s.store, "diffs.json")
	if err != nil {
		return err
	}
	for i := range diffs {
		s.diffs[diffs[i].ID] = &diffs[i]
	}
	evs, err := store.LoadFile[model.Evidence](s.store, "evidence.json")
	if err != nil {
		return err
	}
	for i := range evs {
		s.evidence[evs[i].ID] = &evs[i]
	}
	return nil
}

func (s *Service) id(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%d-%d", prefix, s.now().UnixNano(), s.seq)
}

func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

func (s *Service) snapshotTasks() []model.Task {
	out := make([]model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b model.Task) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) snapshotPlans() []model.Plan {
	out := make([]model.Plan, 0, len(s.plans))
	for _, p := range s.plans {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b model.Plan) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) snapshotQuestions() []model.Question {
	out := make([]model.Question, 0, len(s.questions))
	for _, q := range s.questions {
		out = append(out, *q)
	}
	slices.SortFunc(out, func(a, b model.Question) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) snapshotBatches() []model.Batch {
	out := make([]model.Batch, 0, len(s.batches))
	for _, b := range s.batches {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b model.Batch) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) snapshotDiffs() []model.Divergence {
	out := make([]model.Divergence, 0, len(s.diffs))
	for _, d := range s.diffs {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b model.Divergence) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) snapshotEvidence() []model.Evidence {
	out := make([]model.Evidence, 0, len(s.evidence))
	for _, e := range s.evidence {
		out = append(out, *e)
	}
	slices.SortFunc(out, func(a, b model.Evidence) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Service) flush() error {
	if err := s.store.SaveTasks(s.snapshotTasks()); err != nil {
		return err
	}
	if err := s.store.SavePlans(s.snapshotPlans()); err != nil {
		return err
	}
	if err := s.store.SaveQuestions(s.snapshotQuestions()); err != nil {
		return err
	}
	if err := s.store.SaveBatches(s.snapshotBatches()); err != nil {
		return err
	}
	if err := s.store.SaveDiffs(s.snapshotDiffs()); err != nil {
		return err
	}
	return s.store.SaveEvidence(s.snapshotEvidence())
}

func (s *Service) taskLocked(id string) (*model.Task, error) {
	t, ok := s.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, id)
	}
	return t, nil
}
