// Package store persists service state to plain JSON files.
//
// Four files live under the data directory:
//   - state.json          contracts, clauses, derived views and generation
//   - interpretations.json human explanations keyed by clause
//   - snapshots.json       rollback point metadata
//   - snapshot_<id>.json   full state captured per rollback point
//
// Every write is a temp-file rename so readers never observe a partial file.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"contractobligations/internal/domain"
)

var ErrNotFound = errors.New("not found")

type State struct {
	Contracts   []domain.Contract                `json:"contracts"`
	Clauses     []domain.Clause                  `json:"clauses"`
	Obligations map[string]domain.ObligationView `json:"obligations"`
	Conflicts   []domain.Conflict                `json:"conflicts"`
	Cycles      []json.RawMessage                `json:"cycles,omitempty"`
	Generation  int64                            `json:"generation"`
	UpdatedAt   string                           `json:"updatedAt,omitempty"`
}

type Store struct {
	mu  sync.RWMutex
	dir string
}

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{dir: dir}
	if err := s.ensureFiles(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

func (s *Store) ensureFiles() error {
	defaults := map[string]any{
		"state.json":           State{Obligations: map[string]domain.ObligationView{}},
		"interpretations.json": map[string][]domain.Interpretation{},
		"snapshots.json":       []domain.SnapshotMeta{},
	}
	for name, value := range defaults {
		if _, err := os.Stat(s.path(name)); errors.Is(err, os.ErrNotExist) {
			if err := s.writeJSON(s.path(name), value); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON[T any](path string) (T, error) {
	var value T
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if len(data) == 0 {
		return value, nil
	}
	err = json.Unmarshal(data, &value)
	return value, err
}

func (s *Store) Lock()    { s.mu.Lock() }
func (s *Store) Unlock()  { s.mu.Unlock() }
func (s *Store) RLock()   { s.mu.RLock() }
func (s *Store) RUnlock() { s.mu.RUnlock() }

func (s *Store) LoadState() (State, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return readJSON[State](s.path("state.json"))
}

func (s *Store) SaveState(state State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(s.path("state.json"), state)
}

func (s *Store) LoadInterpretations() (map[string][]domain.Interpretation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return readJSON[map[string][]domain.Interpretation](s.path("interpretations.json"))
}

func (s *Store) SaveInterpretations(byClause map[string][]domain.Interpretation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(s.path("interpretations.json"), byClause)
}

func (s *Store) LoadSnapshots() ([]domain.SnapshotMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return readJSON[[]domain.SnapshotMeta](s.path("snapshots.json"))
}

func (s *Store) SaveSnapshots(metas []domain.SnapshotMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(s.path("snapshots.json"), metas)
}

// SaveSnapshot writes a full state copy, returns its checksum and file name.
func (s *Store) SaveSnapshot(id string, state State) (checksum, file string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	file = "snapshot_" + id + ".json"
	tmp := s.path(file + ".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmp, s.path(file)); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(sum[:]), file, nil
}

// LoadSnapshot reads and checksum-verifies a rollback point.
func (s *Store) LoadSnapshot(meta domain.SnapshotMeta) (State, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.path(meta.File))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{}, fmt.Errorf("%w: snapshot file %s", ErrNotFound, meta.File)
		}
		return State{}, err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != meta.SHA256 {
		return State{}, fmt.Errorf("snapshot %s checksum mismatch: got %s want %s", meta.ID, got, meta.SHA256)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, err
	}
	return state, nil
}
