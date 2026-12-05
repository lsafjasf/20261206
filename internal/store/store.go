// Package store persists engine state and immutable batches as JSON files.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/jsonfile"
)

const (
	stateFile    = "state.json"
	failuresFile = "failures.json"
	batchDir     = "batches"
)

// Store owns all mutable and append-only JSON persistence for the service.
type Store struct {
	mu        sync.Mutex
	dir       string
	nextBatch int
}

// New opens a store rooted at dataDir, creating directories as needed.
func New(dataDir string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dataDir, batchDir), 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dataDir, nextBatch: 1}
	entries, err := os.ReadDir(filepath.Join(dataDir, batchDir))
	if err != nil {
		return nil, err
	}
	maxSeq := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		if !strings.HasPrefix(name, "batch-") {
			continue
		}
		seq, err := strconv.Atoi(strings.TrimPrefix(name, "batch-"))
		if err == nil && seq > maxSeq {
			maxSeq = seq
		}
	}
	s.nextBatch = maxSeq + 1
	return s, nil
}

// StatePath exposes the state file location for diagnostics.
func (s *Store) StatePath() string {
	return filepath.Join(s.dir, stateFile)
}

// LoadState returns the persisted mutable state.
func (s *Store) LoadState() (domain.State, bool, error) {
	var state domain.State
	found, err := jsonfile.Read(s.StatePath(), &state)
	return state, found, err
}

// SaveState atomically persists plans, baseline, and approval state.
func (s *Store) SaveState(state domain.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return jsonfile.Write(s.StatePath(), state)
}

// NewBatch reserves a deterministic batch id and initializes its metadata.
func (s *Store) NewBatch(trigger, caller string, now time.Time, gate domain.WriteGate) domain.Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	seq := s.nextBatch
	s.nextBatch++
	return domain.Batch{
		ID:        fmt.Sprintf("batch-%06d", seq),
		Sequence:  seq,
		Trigger:   trigger,
		Caller:    caller,
		CreatedAt: now.UTC(),
		Gate:      gate,
	}
}

// AppendBatch writes one immutable batch JSON file.
func (s *Store) AppendBatch(batch domain.Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, batchDir, batch.ID+".json")
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("batch %s already exists", batch.ID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return jsonfile.Write(path, batch)
}

// GetBatch loads a single immutable batch.
func (s *Store) GetBatch(id string) (domain.Batch, error) {
	if !strings.HasPrefix(id, "batch-") || strings.Contains(id, "/") {
		return domain.Batch{}, errors.New("invalid batch id")
	}
	var batch domain.Batch
	found, err := jsonfile.Read(filepath.Join(s.dir, batchDir, id+".json"), &batch)
	if err != nil {
		return domain.Batch{}, err
	}
	if !found {
		return domain.Batch{}, os.ErrNotExist
	}
	return batch, nil
}

// ListBatches returns compact summaries sorted by sequence.
func (s *Store) ListBatches() ([]domain.BatchSummary, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, batchDir))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "batch-") &&
			strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	out := make([]domain.BatchSummary, 0, len(names))
	for _, name := range names {
		var batch domain.Batch
		found, err := jsonfile.Read(filepath.Join(s.dir, batchDir, name), &batch)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, batch.Summary())
		}
	}
	return out, nil
}

// AppendFailures appends request failures to a single auditable JSON file.
func (s *Store) AppendFailures(records []domain.Failure) error {
	if len(records) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var existing []domain.Failure
	if _, err := jsonfile.Read(filepath.Join(s.dir, failuresFile), &existing); err != nil {
		return err
	}
	existing = append(existing, records...)
	return jsonfile.Write(filepath.Join(s.dir, failuresFile), existing)
}

// ListFailures returns retained failures, optionally filtered by caller.
func (s *Store) ListFailures(caller string) ([]domain.Failure, error) {
	var out []domain.Failure
	_, err := jsonfile.Read(filepath.Join(s.dir, failuresFile), &out)
	if err != nil {
		return nil, err
	}
	if caller == "" {
		return out, nil
	}
	filtered := make([]domain.Failure, 0, len(out))
	for _, failure := range out {
		if failure.Caller == caller {
			filtered = append(filtered, failure)
		}
	}
	return filtered, nil
}
