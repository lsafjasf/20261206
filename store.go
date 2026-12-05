package vswitch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Store persists batches and comparison reports as JSON files.
type Store struct {
	dir string
}

// NewStore creates the data directory layout under dir.
func NewStore(dir string) (*Store, error) {
	for _, sub := range []string{"batches", "compare"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create store dir: %w", err)
		}
	}
	return &Store{dir: dir}, nil
}

func writeJSONAtomic(path string, v any) error {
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

// SaveBatch writes the batch to batches/<id>.json atomically.
func (s *Store) SaveBatch(b *Batch) error {
	return writeJSONAtomic(filepath.Join(s.dir, "batches", b.ID+".json"), b)
}

// LoadBatch reads a previously saved batch.
func (s *Store) LoadBatch(id string) (*Batch, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, "batches", id+".json"))
	if err != nil {
		return nil, fmt.Errorf("load batch %s: %w", id, err)
	}
	var b Batch
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("decode batch %s: %w", id, err)
	}
	return &b, nil
}

// SaveReport writes a stream comparison report to compare/<id>.json.
func (s *Store) SaveReport(r *DiffReport) error {
	return writeJSONAtomic(filepath.Join(s.dir, "compare", r.ID+".json"), r)
}
