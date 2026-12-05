package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

var ErrCheckpointNotFound = errors.New("checkpoint not found")

type state struct {
	Version      int                   `json:"version"`
	NextSequence uint64                `json:"next_sequence"`
	Checkpoints  map[string]Checkpoint `json:"checkpoints"`
	Handoffs     []Handoff             `json:"handoffs"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	state state
}

type Tx struct {
	state state
}

func NewStore(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("store path is required")
	}
	s := &Store{path: path, state: emptyState()}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read handoff store: %w", err)
		}
		return s, nil
	}
	if err := json.Unmarshal(data, &s.state); err != nil {
		return nil, fmt.Errorf("decode handoff store: %w", err)
	}
	if s.state.Checkpoints == nil {
		s.state.Checkpoints = make(map[string]Checkpoint)
	}
	if s.state.Version == 0 {
		s.state.Version = 1
	}
	return s, nil
}

func emptyState() state {
	return state{
		Version:     1,
		Checkpoints: make(map[string]Checkpoint),
		Handoffs:    make([]Handoff, 0),
	}
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) WithTx(fn func(*Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := cloneState(s.state)
	tx := &Tx{state: next}
	if err := fn(tx); err != nil {
		return err
	}
	if err := s.persist(tx.state); err != nil {
		return err
	}
	s.state = tx.state
	return nil
}

func (s *Store) Checkpoint(taskID string) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.state.Checkpoints[taskID]
	if !ok {
		return Checkpoint{}, ErrCheckpointNotFound
	}
	return cloneCheckpoint(cp), nil
}

func (s *Store) Handoffs(taskID string, limit int) []Handoff {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := make([]Handoff, 0, len(s.state.Handoffs))
	for i := len(s.state.Handoffs) - 1; i >= 0; i-- {
		item := s.state.Handoffs[i]
		if taskID != "" && item.TaskID != taskID {
			continue
		}
		items = append(items, cloneHandoff(item))
		if limit > 0 && len(items) == limit {
			break
		}
	}
	return items
}

func (s *Store) LatestSequence() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.NextSequence
}

func (tx *Tx) Checkpoint(taskID string) (Checkpoint, error) {
	cp, ok := tx.state.Checkpoints[taskID]
	if !ok {
		return Checkpoint{}, ErrCheckpointNotFound
	}
	return cloneCheckpoint(cp), nil
}

func (tx *Tx) SetCheckpoint(cp Checkpoint) error {
	if cp.TaskID == "" {
		return errors.New("checkpoint task id is required")
	}
	if cp.Version == 0 {
		return errors.New("checkpoint version must be positive")
	}
	if previous, ok := tx.state.Checkpoints[cp.TaskID]; ok && cp.Version <= previous.Version {
		return fmt.Errorf("checkpoint version %d would overwrite current version %d", cp.Version, previous.Version)
	}
	tx.state.Checkpoints[cp.TaskID] = cloneCheckpoint(cp)
	return nil
}

func (tx *Tx) AppendHandoff(item Handoff) {
	tx.state.Handoffs = append(tx.state.Handoffs, cloneHandoff(item))
}

func (tx *Tx) NextSequence() uint64 {
	tx.state.NextSequence++
	return tx.state.NextSequence
}

func (tx *Tx) CheckpointCount() int {
	return len(tx.state.Checkpoints)
}

func (tx *Tx) HandoffCount() int {
	return len(tx.state.Handoffs)
}

func (s *Store) persist(next state) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create store directory: %w", err)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("encode handoff store: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".handoff-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary store: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("set store permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temporary store: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temporary store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary store: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace handoff store: %w", err)
	}
	return nil
}

func cloneState(in state) state {
	out := state{
		Version:      in.Version,
		NextSequence: in.NextSequence,
		Checkpoints:  make(map[string]Checkpoint, len(in.Checkpoints)),
		Handoffs:     make([]Handoff, len(in.Handoffs)),
	}
	for taskID, cp := range in.Checkpoints {
		out.Checkpoints[taskID] = cloneCheckpoint(cp)
	}
	for i, item := range in.Handoffs {
		out.Handoffs[i] = cloneHandoff(item)
	}
	return out
}

func cloneCheckpoint(in Checkpoint) Checkpoint {
	out := in
	out.Candidate = cloneJSON(in.Candidate)
	out.Plan = cloneJSON(in.Plan)
	return out
}

func cloneHandoff(in Handoff) Handoff {
	out := in
	out.Compatibility = append([]Reason(nil), in.Compatibility...)
	out.RejectionReasons = append([]Reason(nil), in.RejectionReasons...)
	out.Candidate = cloneJSON(in.Candidate)
	out.Plan = cloneJSON(in.Plan)
	out.Parameters = cloneRawMap(in.Parameters)
	out.MappedParameters = cloneRawMap(in.MappedParameters)
	return out
}

func cloneRawMap(in map[string]json.RawMessage) map[string]json.RawMessage {
	if in == nil {
		return nil
	}
	out := make(map[string]json.RawMessage, len(in))
	for key, value := range in {
		out[key] = cloneJSON(value)
	}
	return out
}

func cloneJSON(in json.RawMessage) json.RawMessage {
	if in == nil {
		return nil
	}
	return append(json.RawMessage(nil), in...)
}

func sortReasons(reasons []Reason) {
	sort.SliceStable(reasons, func(i, j int) bool {
		if reasons[i].Field == reasons[j].Field {
			return reasons[i].Code < reasons[j].Code
		}
		return reasons[i].Field < reasons[j].Field
	})
}
