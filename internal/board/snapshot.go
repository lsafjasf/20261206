package board

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Snapshot is an immutable leaderboard snapshot recorded as JSON.
type Snapshot struct {
	ID            string        `json:"id"`
	CreatedAt     time.Time     `json:"created_at"`
	Reason        string        `json:"reason"` // e.g. "manual", "withdrawal:s123"
	EvalVersion   string        `json:"eval_version"`
	RefusalPolicy RefusalPolicy `json:"refusal_policy"`
	Ranking       RankResult    `json:"ranking"`
}

// Exception is a manual override recorded by a human operator.
type Exception struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Author    string    `json:"author"`
	Model     string    `json:"model"`
	SampleID  string    `json:"sample_id,omitempty"`
	Action    string    `json:"action"` // e.g. "exclude_model", "restore_sample"
	Reason    string    `json:"reason"`
}

// FileStore persists snapshots and exceptions as JSON files in a dir.
type FileStore struct {
	Dir string
}

func (fs *FileStore) snapshotsPath() string  { return filepath.Join(fs.Dir, "snapshots.json") }
func (fs *FileStore) exceptionsPath() string { return filepath.Join(fs.Dir, "exceptions.json") }

// SaveSnapshot appends a snapshot to snapshots.json.
func (fs *FileStore) SaveSnapshot(snap Snapshot) error {
	snaps, err := fs.LoadSnapshots()
	if err != nil {
		return err
	}
	snaps = append(snaps, snap)
	return writeJSONAtomic(fs.snapshotsPath(), snaps)
}

func (fs *FileStore) LoadSnapshots() ([]Snapshot, error) {
	var snaps []Snapshot
	err := readJSON(fs.snapshotsPath(), &snaps)
	return snaps, err
}

// SaveException appends a manual exception to exceptions.json.
func (fs *FileStore) SaveException(ex Exception) error {
	exs, err := fs.LoadExceptions()
	if err != nil {
		return err
	}
	exs = append(exs, ex)
	return writeJSONAtomic(fs.exceptionsPath(), exs)
}

func (fs *FileStore) LoadExceptions() ([]Exception, error) {
	var exs []Exception
	err := readJSON(fs.exceptionsPath(), &exs)
	return exs, err
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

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
