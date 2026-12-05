// Package store persists snapshots, grouped recalls and the whole rewrite
// archive as JSON files.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rewriteguard/internal/domain"
)

var ErrNotFound = errors.New("record not found")

// Store owns the data directory layout.
type Store struct {
	root string
}

// New creates the data directory structure.
func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		root = "data"
	}
	s := &Store{root: root}
	for _, dir := range []string{s.root, filepath.Join(s.root, "snapshots"), filepath.Join(s.root, "recalls")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create data directory %s: %w", dir, err)
		}
	}
	return s, nil
}

// Root returns the configured data directory.
func (s *Store) Root() string { return s.root }

// ArchivePath returns the single rewrite archive file path.
func (s *Store) ArchivePath() string {
	return filepath.Join(s.root, "rewrite-archive.json")
}

// SaveSnapshot writes data/snapshots/<id>.json atomically.
func (s *Store) SaveSnapshot(record domain.SnapshotRecord) error {
	if err := safeID(record.Snapshot.ID); err != nil {
		return err
	}
	return writeJSONAtomic(s.snapshotPath(record.Snapshot.ID), record, 0o600)
}

// LoadSnapshot reads one snapshot record.
func (s *Store) LoadSnapshot(id string) (domain.SnapshotRecord, error) {
	var record domain.SnapshotRecord
	if err := safeID(id); err != nil {
		return record, err
	}
	if err := readJSON(s.snapshotPath(id), &record); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return record, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return record, err
	}
	return record, nil
}

// ListSnapshots reads every snapshot file in stable filename order.
func (s *Store) ListSnapshots() ([]domain.SnapshotRecord, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "snapshots"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []domain.SnapshotRecord{}, nil
		}
		return nil, err
	}
	out := make([]domain.SnapshotRecord, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var record domain.SnapshotRecord
		if err := readJSON(filepath.Join(s.root, "snapshots", entry.Name()), &record); err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}

// SaveRecall writes data/recalls/<snapshot_id>.json atomically.
func (s *Store) SaveRecall(group domain.RecallGroup) error {
	if err := safeID(group.SnapshotID); err != nil {
		return err
	}
	return writeJSONAtomic(s.recallPath(group.SnapshotID), group, 0o600)
}

// LoadRecall reads one grouped recall.
func (s *Store) LoadRecall(snapshotID string) (domain.RecallGroup, error) {
	var group domain.RecallGroup
	if err := safeID(snapshotID); err != nil {
		return group, err
	}
	if err := readJSON(s.recallPath(snapshotID), &group); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return group, fmt.Errorf("%w: recall %s", ErrNotFound, snapshotID)
		}
		return group, err
	}
	return group, nil
}

// LoadArchive reads the rewrite archive. A missing archive is an empty one.
func (s *Store) LoadArchive() (domain.ArchiveDocument, error) {
	var doc domain.ArchiveDocument
	err := readJSON(s.ArchivePath(), &doc)
	if errors.Is(err, os.ErrNotExist) {
		return domain.ArchiveDocument{
			SchemaVersion:  "1",
			RewriteRecords: []domain.ArchiveRecord{},
			Selections:     []domain.Selection{},
			Invalidations:  []domain.Invalidation{},
		}, nil
	}
	if err != nil {
		return doc, err
	}
	return doc, nil
}

// SaveArchive writes the whole validated archive atomically.
func (s *Store) SaveArchive(doc domain.ArchiveDocument) error {
	if doc.SchemaVersion == "" {
		return fmt.Errorf("archive schema version is empty")
	}
	return writeJSONAtomic(s.ArchivePath(), doc, 0o600)
}

func (s *Store) snapshotPath(id string) string {
	return filepath.Join(s.root, "snapshots", id+".json")
}

func (s *Store) recallPath(snapshotID string) string {
	return filepath.Join(s.root, "recalls", snapshotID+".json")
}

func safeID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("empty record id")
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("unsafe record id %q", id)
	}
	return nil
}
