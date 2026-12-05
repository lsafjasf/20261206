package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Store persists checkpoints, success evidence and raw error responses
// as JSON files under a data dir, using the process's current permissions.
type Store struct {
	Dir string
}

func NewStore(dir string) *Store { return &Store{Dir: dir} }

func (s *Store) batchDir(batchID string) string {
	return filepath.Join(s.Dir, "batches", batchID)
}

// SaveCheckpoint atomically writes the batch checkpoint (tmp + rename).
func (s *Store) SaveCheckpoint(c *Checkpoint) error {
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	dir := s.batchDir(c.BatchID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".checkpoint.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "checkpoint.json"))
}

// LoadCheckpoint reads a checkpoint; returns fs.ErrNotExist wrapped when absent.
func (s *Store) LoadCheckpoint(batchID string) (*Checkpoint, error) {
	data, err := os.ReadFile(filepath.Join(s.batchDir(batchID), "checkpoint.json"))
	if err != nil {
		return nil, err
	}
	var c Checkpoint
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("corrupt checkpoint for %s: %w", batchID, err)
	}
	return &c, nil
}

// SaveEvidence records the raw success body for one idempotency key.
func (s *Store) SaveEvidence(batchID, key string, body []byte) error {
	return s.writeJSON(filepath.Join(s.batchDir(batchID), "success"), key, body)
}

// SaveError records the raw error response body for one idempotency key.
func (s *Store) SaveError(batchID, key string, body []byte) error {
	return s.writeJSON(filepath.Join(s.batchDir(batchID), "errors"), key, body)
}

func (s *Store) writeJSON(dir, key string, body []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if !json.Valid(body) {
		body, _ = json.Marshal(map[string]string{"raw": string(body)})
	}
	return os.WriteFile(filepath.Join(dir, key+".json"), body, 0o600)
}

// Exists reports whether a checkpoint exists for the batch.
func (s *Store) Exists(batchID string) bool {
	_, err := s.LoadCheckpoint(batchID)
	return err == nil
}

// IsNotExist reports whether err means the checkpoint is missing.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
