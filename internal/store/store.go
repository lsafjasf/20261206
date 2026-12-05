// Package store provides atomic JSON persistence for service state and
// migration snapshot files.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"deprecatedapi/internal/model"
)

type Store struct {
	dir          string
	snapshotsDir string
	statePath    string
	mu           sync.Mutex
	state        *model.State
}

func New(dir string) *Store {
	return &Store{
		dir:          dir,
		snapshotsDir: filepath.Join(dir, "snapshots"),
		statePath:    filepath.Join(dir, "state.json"),
		state:        model.NewState(),
	}
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) {
		s.state = model.NewState()
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	var state model.State
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("decode state: %w", err)
	}
	normalize(&state)
	s.state = &state
	return nil
}

func normalize(state *model.State) {
	if state.SchemaVersion == 0 {
		state.SchemaVersion = 1
	}
	if state.Callers == nil {
		state.Callers = map[string]model.CallerState{}
	}
	if state.CallSites == nil {
		state.CallSites = map[string]model.CallSite{}
	}
	if state.Groups == nil {
		state.Groups = map[string]model.Group{}
	}
	if state.Reminders == nil {
		state.Reminders = map[string]model.Reminder{}
	}
	if state.Snapshots == nil {
		state.Snapshots = map[string]model.SnapshotRecord{}
	}
}

func (s *Store) View() model.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(*s.state)
}

func (s *Store) Initialize(state *model.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if state == nil {
		return errors.New("state is required")
	}
	normalize(state)
	if err := s.persistLocked(state); err != nil {
		return err
	}
	s.state = cloneStatePointer(*state)
	return nil
}

// Update applies fn to a private deep copy and commits only when fn succeeds.
// This makes multi-group confirmations all-or-nothing.
func (s *Store) Update(fn func(*model.State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	working := cloneStatePointer(*s.state)
	if err := fn(working); err != nil {
		return err
	}
	normalize(working)
	if err := s.persistLocked(working); err != nil {
		return err
	}
	s.state = working
	return nil
}

func (s *Store) persistLocked(state *model.State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	return writeAtomic(filepath.Join(s.dir, "state.json"), data)
}

func (s *Store) WriteSnapshot(id string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.snapshotsDir, 0o755); err != nil {
		return "", fmt.Errorf("create snapshot directory: %w", err)
	}
	path := filepath.Join(s.snapshotsDir, id+".json")
	if err := writeAtomic(path, data); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Store) WriteSnapshotIndex(records map[string]model.SnapshotRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.snapshotsDir, 0o755); err != nil {
		return fmt.Errorf("create snapshot directory: %w", err)
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	list := make([]model.SnapshotRecord, 0, len(ids))
	for _, id := range ids {
		list = append(list, records[id])
	}
	data, err := json.MarshalIndent(struct {
		Snapshots []model.SnapshotRecord `json:"snapshots"`
	}{Snapshots: list}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode snapshot index: %w", err)
	}
	return writeAtomic(filepath.Join(s.snapshotsDir, "index.json"), data)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		return fmt.Errorf("chmod temporary file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

func cloneState(state model.State) model.State {
	return *cloneStatePointer(state)
}

func cloneStatePointer(state model.State) *model.State {
	data, err := json.Marshal(state)
	if err != nil {
		panic(fmt.Sprintf("clone state: %v", err))
	}
	var clone model.State
	if err := json.Unmarshal(data, &clone); err != nil {
		panic(fmt.Sprintf("clone state: %v", err))
	}
	normalize(&clone)
	return &clone
}
