package svc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

func jsonUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// writeJSONAtomic writes v as indented JSON via a temp file + rename.
func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Store persists tasks, checkpoints and the audit log as JSON files.
type Store struct {
	mu  sync.Mutex
	dir string
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "checkpoints"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) taskPath(id string) string { return filepath.Join(s.dir, "tasks", id+".json") }
func (s *Store) cpPath(id string) string   { return filepath.Join(s.dir, "checkpoints", id+".json") }
func (s *Store) auditPath() string         { return filepath.Join(s.dir, "audit.json") }

var ErrNotFound = errors.New("svc: not found")

func (s *Store) SaveTask(t *Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.taskPath(t.ID), t)
}

func (s *Store) LoadTask(id string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t Task
	if err := readJSON(s.taskPath(id), &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) SaveCheckpoint(cp *Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.cpPath(cp.TaskID), cp)
}

// LoadCheckpoint returns the checkpoint, or a fresh initialized one.
func (s *Store) LoadCheckpoint(taskID string, t *Task) (*Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cp Checkpoint
	err := readJSON(s.cpPath(taskID), &cp)
	if errors.Is(err, ErrNotFound) {
		cp = Checkpoint{TaskID: taskID, Nodes: map[string]NodeRecord{}}
		for _, n := range t.Nodes {
			cp.Nodes[n.ID] = NodeRecord{State: NodePending}
		}
		return &cp, nil
	}
	if err != nil {
		return nil, err
	}
	if cp.Nodes == nil {
		cp.Nodes = map[string]NodeRecord{}
	}
	return &cp, nil
}

func (s *Store) AppendAudit(e AuditEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var entries []AuditEntry
	if err := readJSON(s.auditPath(), &entries); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	entries = append(entries, e)
	return writeJSONAtomic(s.auditPath(), entries)
}

func (s *Store) Audit() ([]AuditEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var entries []AuditEntry
	if err := readJSON(s.auditPath(), &entries); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := jsonUnmarshal(data, v); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}
