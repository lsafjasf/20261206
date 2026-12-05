// Package store persists answer snapshots as JSON files on local disk.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store is a directory-backed JSON snapshot store.
type Store struct {
	dir string
	mu  sync.Mutex
	seq int
}

// New creates the snapshot directory if needed.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create snapshot dir %q: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// SnapshotRecord is the persisted envelope for one answer.
type SnapshotRecord struct {
	SnapshotID string          `json:"snapshotId"`
	SavedAt    string          `json:"savedAt"`
	Payload    json.RawMessage `json:"payload"`
}

// Save writes payload as <id>.json atomically and returns the record metadata.
func (s *Store) Save(snapshotID string, payload any) (*SnapshotRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record := &SnapshotRecord{
		SnapshotID: snapshotID,
		SavedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	envelope, err := json.MarshalIndent(struct {
		SnapshotID string `json:"snapshotId"`
		SavedAt    string `json:"savedAt"`
		Payload    any    `json:"payload"`
	}{
		SnapshotID: record.SnapshotID,
		SavedAt:    record.SavedAt,
		Payload:    payload,
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal snapshot: %w", err)
	}
	record.Payload = append(json.RawMessage(nil), envelope...)
	record.Payload = json.RawMessage(envelope)

	path := filepath.Join(s.dir, snapshotID+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, envelope, 0o644); err != nil {
		return nil, fmt.Errorf("write snapshot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, fmt.Errorf("finalize snapshot: %w", err)
	}
	if err := s.rewriteIndexLocked(record); err != nil {
		return nil, err
	}
	return record, nil
}

// Get loads one snapshot by id.
func (s *Store) Get(snapshotID string) (*SnapshotRecord, error) {
	path := filepath.Join(s.dir, filepath.Clean(snapshotID)+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read snapshot %q: %w", snapshotID, err)
	}
	record := &SnapshotRecord{
		SnapshotID: snapshotID,
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, fmt.Errorf("parse snapshot %q: %w", snapshotID, err)
	}
	record.Payload = raw
	return record, nil
}

// List returns every saved snapshot record, oldest first.
func (s *Store) List() ([]SnapshotRecord, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}
	var out []SnapshotRecord
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".json" || name == "index.json" {
			continue
		}
		record, err := s.Get(strings.TrimSuffix(name, ".json"))
		if err != nil {
			return nil, err
		}
		out = append(out, *record)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SavedAt < out[j].SavedAt })
	return out, nil
}

// NextID mints a sortable snapshot id.
func (s *Store) NextID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("snap-%s-%04d", time.Now().UTC().Format("20060102T150405.000000"), s.seq)
}

func (s *Store) rewriteIndexLocked(latest *SnapshotRecord) error {
	records, err := s.List()
	if err != nil {
		return err
	}
	found := false
	for i := range records {
		if records[i].SnapshotID == latest.SnapshotID {
			records[i] = *latest
			found = true
		}
	}
	if !found {
		records = append(records, *latest)
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "index.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
