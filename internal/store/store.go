package store

import (
	"errors"
	"path/filepath"
	"sync"

	"reconcile/internal/domain"
)

var ErrNotFound = errors.New("record not found")

// Store 以 JSON 文件持久化本地任务与外部记录镜像。
type Store struct {
	mu       sync.RWMutex
	dir      string
	tasks    map[string]*domain.Task
	external map[string]*domain.ExternalRecord
}

func New(dir string) *Store {
	return &Store{
		dir:      dir,
		tasks:    map[string]*domain.Task{},
		external: map[string]*domain.ExternalRecord{},
	}
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var tasks []domain.Task
	if err := LoadJSON(filepath.Join(s.dir, "tasks.json"), &tasks); err != nil {
		return err
	}
	for i := range tasks {
		t := tasks[i]
		s.tasks[t.TaskID] = &t
	}

	var records []domain.ExternalRecord
	if err := LoadJSON(filepath.Join(s.dir, "external_records.json"), &records); err != nil {
		return err
	}
	for i := range records {
		r := records[i]
		s.external[key(r.RequestID, r.IdempotencyKey)] = &r
	}
	return nil
}

func key(requestID, idemKey string) string {
	return requestID + "|" + idemKey
}

// FindTaskByIdempotency 按幂等键定位任务，用于防重复提交。
func (s *Store) FindTaskByIdempotency(idemKey string) (*domain.Task, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.tasks {
		if t.IdempotencyKey == idemKey {
			return cloneTask(t), true
		}
	}
	return nil, false
}

func (s *Store) GetTask(taskID string) (*domain.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[taskID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneTask(t), nil
}

func (s *Store) ListTasks() []domain.Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, *cloneTask(t))
	}
	return out
}

// PutTask 写入任务并落盘。
func (s *Store) PutTask(t *domain.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[t.TaskID] = cloneTask(t)
	return s.persistTasksLocked()
}

func (s *Store) GetExternal(requestID, idemKey string) (*domain.ExternalRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.external[key(requestID, idemKey)]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (s *Store) PutExternal(r *domain.ExternalRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.external[key(r.RequestID, r.IdempotencyKey)] = r
	return s.persistExternalLocked()
}

func (s *Store) persistTasksLocked() error {
	tasks := make([]domain.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, *t)
	}
	return WriteJSONAtomic(filepath.Join(s.dir, "tasks.json"), tasks)
}

func (s *Store) persistExternalLocked() error {
	records := make([]domain.ExternalRecord, 0, len(s.external))
	for _, r := range s.external {
		records = append(records, *r)
	}
	return WriteJSONAtomic(filepath.Join(s.dir, "external_records.json"), records)
}

func cloneTask(t *domain.Task) *domain.Task {
	cp := *t
	cp.Snapshots = append([]domain.Snapshot(nil), t.Snapshots...)
	return &cp
}
