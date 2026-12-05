// Package store persists adjudications and archived thresholds to
// JSON batch files on disk.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"reviewd/internal/model"
)

// batchSize caps how many records one batch file holds before rotation.
const batchSize = 100

// Store appends records to numbered JSON batch files under a root dir.
type Store struct {
	mu   sync.Mutex
	root string
}

// New creates a Store rooted at dir, creating subdirectories as needed.
func New(root string) (*Store, error) {
	for _, sub := range []string{"adjudications", "thresholds"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			return nil, err
		}
	}
	return &Store{root: root}, nil
}

// latestBatch returns the highest batch number in a subdirectory,
// or 0 when no batch file exists yet.
func latestBatch(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	latest := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "batch-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "batch-"), ".json"))
		if err == nil && n > latest {
			latest = n
		}
	}
	return latest, nil
}

// appendRecord loads the current batch file, appends one record, and
// rotates to a new batch when the file already holds batchSize records.
// It returns the batch number the record was written to.
func appendRecord[T any](dir string, record T) (int, error) {
	batch, err := latestBatch(dir)
	if err != nil {
		return 0, err
	}
	var records []json.RawMessage
	if batch > 0 {
		path := filepath.Join(dir, fmt.Sprintf("batch-%04d.json", batch))
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		if err := json.Unmarshal(data, &records); err != nil {
			return 0, err
		}
	}
	if batch == 0 || len(records) >= batchSize {
		batch++
		records = nil
	}
	if br, ok := any(&record).(interface{ SetBatch(int) }); ok {
		br.SetBatch(batch)
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return 0, err
	}
	records = append(records, raw)
	out, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return 0, err
	}
	path := filepath.Join(dir, fmt.Sprintf("batch-%04d.json", batch))
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return 0, err
	}
	return batch, nil
}

// SaveAdjudication persists a human adjudication and returns its batch.
func (s *Store) SaveAdjudication(a model.Adjudication) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return appendRecord(filepath.Join(s.root, "adjudications"), a)
}

// SaveThreshold archives a rule's previous threshold and returns its batch.
func (s *Store) SaveThreshold(t model.ThresholdRecord) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return appendRecord(filepath.Join(s.root, "thresholds"), t)
}

// readAll loads every record from every batch file in a subdirectory.
func readAll[T any](dir string) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "batch-") && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []T
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var records []T
		if err := json.Unmarshal(data, &records); err != nil {
			return nil, err
		}
		out = append(out, records...)
	}
	return out, nil
}

// Adjudications returns all persisted adjudications in batch order.
func (s *Store) Adjudications() ([]model.Adjudication, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readAll[model.Adjudication](filepath.Join(s.root, "adjudications"))
}

// Thresholds returns all archived threshold records in batch order.
func (s *Store) Thresholds() ([]model.ThresholdRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readAll[model.ThresholdRecord](filepath.Join(s.root, "thresholds"))
}
