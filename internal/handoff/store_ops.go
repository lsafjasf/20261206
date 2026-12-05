package handoff

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CreateTask inserts a brand-new task; duplicate IDs are rejected.
func (s *FileStore) CreateTask(ctx context.Context, task *Task) error {
	if !validID(task.ID) {
		return errUnsafeID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; ok {
		return fmt.Errorf("task %s already exists", task.ID)
	}
	if err := writeAtomic(s.taskPath(task.ID), task); err != nil {
		return err
	}
	cp, err := clone(task)
	if err != nil {
		return err
	}
	s.tasks[task.ID] = cp
	return nil
}

// GetTask returns a deep copy so callers cannot mutate cached state directly.
func (s *FileStore) GetTask(ctx context.Context, id string) (*Task, error) {
	s.mu.RLock()
	task, ok := s.tasks[id]
	s.mu.RUnlock()
	if !ok {
		return nil, newError(CodeNotFound, "task "+id+" not found")
	}
	return clone(task)
}

// SaveTask overwrites the task snapshot and cache.
func (s *FileStore) SaveTask(ctx context.Context, task *Task) error {
	if !validID(task.ID) {
		return errUnsafeID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; !ok {
		return newError(CodeNotFound, "task "+task.ID+" not found")
	}
	if err := writeAtomic(s.taskPath(task.ID), task); err != nil {
		return err
	}
	cp, err := clone(task)
	if err != nil {
		return err
	}
	s.tasks[task.ID] = cp
	return nil
}

// SaveHandoff upserts a handoff package snapshot.
func (s *FileStore) SaveHandoff(ctx context.Context, pkg *HandoffPackage) error {
	if !validID(pkg.ID) || !validID(pkg.TaskID) {
		return errUnsafeID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeAtomic(s.handoffPath(pkg.ID), pkg); err != nil {
		return err
	}
	cp, err := clone(pkg)
	if err != nil {
		return err
	}
	s.handoffs[pkg.ID] = cp
	return nil
}

// GetHandoff returns a deep copy of one handoff package.
func (s *FileStore) GetHandoff(ctx context.Context, id string) (*HandoffPackage, error) {
	s.mu.RLock()
	pkg, ok := s.handoffs[id]
	s.mu.RUnlock()
	if !ok {
		return nil, newError(CodeNotFound, "handoff "+id+" not found")
	}
	return clone(pkg)
}

// ListHandoffs returns packages for a task ordered by creation time.
func (s *FileStore) ListHandoffs(ctx context.Context, taskID string) ([]*HandoffPackage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*HandoffPackage, 0)
	for _, pkg := range s.handoffs {
		if pkg.TaskID == taskID {
			cp, err := clone(pkg)
			if err != nil {
				return nil, err
			}
			out = append(out, cp)
		}
	}
	// Order by Attempt then CreatedAt for stable trace output.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].CreatedAt.After(out[j].CreatedAt); j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out, nil
}

// AppendEvent assigns a monotonic per-task sequence number and appends JSONL.
func (s *FileStore) AppendEvent(ctx context.Context, ev Event) (Event, error) {
	if !validID(ev.TaskID) {
		return Event{}, errUnsafeID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq[ev.TaskID]++
	ev.Seq = s.seq[ev.TaskID]
	line, err := json.Marshal(ev)
	if err != nil {
		return Event{}, err
	}
	f, err := os.OpenFile(s.eventPath(ev.TaskID),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return Event{}, err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return Event{}, err
	}
	return ev, nil
}

// Events reads back the full event log for trace queries.
func (s *FileStore) Events(ctx context.Context, taskID string) ([]Event, error) {
	s.mu.RLock()
	path := s.eventPath(taskID)
	s.mu.RUnlock()
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Event{}, nil
		}
		return nil, err
	}
	defer f.Close()
	events := make([]Event, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("corrupt event log: %w", err)
		}
		events = append(events, ev)
	}
	return events, scanner.Err()
}

// load hydrates the cache from disk at startup.
func (s *FileStore) load() error {
	taskDir := filepath.Join(s.root, "tasks")
	entries, err := os.ReadDir(taskDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(taskDir, e.Name()))
		if err != nil {
			return err
		}
		var task Task
		if err := json.Unmarshal(data, &task); err != nil {
			return fmt.Errorf("load task %s: %w", e.Name(), err)
		}
		s.tasks[task.ID] = &task
	}
	hoDir := filepath.Join(s.root, "handoffs")
	entries, err = os.ReadDir(hoDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(hoDir, e.Name()))
		if err != nil {
			return err
		}
		var pkg HandoffPackage
		if err := json.Unmarshal(data, &pkg); err != nil {
			return fmt.Errorf("load handoff %s: %w", e.Name(), err)
		}
		s.handoffs[pkg.ID] = &pkg
	}
	// Rebuild per-task sequence numbers from the append-only logs.
	evDir := filepath.Join(s.root, "events")
	entries, err = os.ReadDir(evDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		taskID := strings.TrimSuffix(e.Name(), ".jsonl")
		events, err := s.Events(context.Background(), taskID)
		if err != nil {
			return err
		}
		var last int64
		for _, ev := range events {
			if ev.Seq > last {
				last = ev.Seq
			}
		}
		s.seq[taskID] = last
	}
	return nil
}
