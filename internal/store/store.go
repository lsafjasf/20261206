// Package store persists reconciliation state to a single JSON file using
// atomic write-and-rename, so a crash can never leave a torn document.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"idemprecon/internal/model"
)

// Store is the file-backed, concurrency-safe state repository.
type Store struct {
	path  string
	mu    sync.RWMutex
	state model.State
	now   func() time.Time
}

// New opens (or creates) the store at path, loading any existing state.
func New(path string) (*Store, error) {
	s := &Store{
		path:  path,
		state: model.State{Version: 1, Records: map[string]*model.Record{}},
		now:   time.Now,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state file: %w", err)
	}
	if len(data) == 0 {
		return nil
	}
	var st model.State
	if err := json.Unmarshal(data, &st); err != nil {
		return fmt.Errorf("parse state file %s: %w", s.path, err)
	}
	if st.Records == nil {
		st.Records = map[string]*model.Record{}
	}
	s.state = st
	return nil
}

// Get returns a copy of the record for key, or model.ErrNotFound.
func (s *Store) Get(key string) (model.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.state.Records[key]
	if !ok {
		return model.Record{}, model.ErrNotFound
	}
	return *r, nil
}

// Has reports whether a record exists for key.
func (s *Store) Has(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.state.Records[key]
	return ok
}

// All returns copies of every record.
func (s *Store) All() []model.Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Record, 0, len(s.state.Records))
	for _, r := range s.state.Records {
		out = append(out, *r)
	}
	return out
}

// Mutate runs fn under the write lock against the live record map, then
// atomically persists the whole document. Returning an error aborts the
// mutation without touching disk.
func (s *Store) Mutate(fn func(records map[string]*model.Record) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := s.cloneLocked()
	if err := fn(s.state.Records); err != nil {
		s.state.Records = snapshot
		return err
	}
	s.state.SavedAt = s.now()
	return s.persistLocked()
}

// cloneLocked produces a deep copy of the records so an aborted mutation can
// be rolled back even though fn operated directly on the live map.
func (s *Store) cloneLocked() map[string]*model.Record {
	data, err := json.Marshal(s.state.Records)
	if err != nil {
		panic(fmt.Sprintf("clone state: %v", err))
	}
	var cloned map[string]*model.Record
	if err := json.Unmarshal(data, &cloned); err != nil {
		panic(fmt.Sprintf("clone state: %v", err))
	}
	return cloned
}

// persistLocked writes to a temp file and renames it into place. Callers
// must hold the write lock.
func (s *Store) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("fsync temp state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	return nil
}
