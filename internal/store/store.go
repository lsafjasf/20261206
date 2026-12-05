// Package store persists import sessions and quarantined rows as JSON files
// on local disk. Every state transition is archived, giving the approval
// workflow an auditable trail.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"csvimport/internal/model"
)

// Store is a mutex-guarded JSON file repository rooted at one directory.
type Store struct {
	root string
	mu   sync.Mutex
}

func New(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "badrows"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Root returns the repository root directory.
func (s *Store) Root() string { return s.root }

// SessionPath is the archive file for a session.
func (s *Store) SessionPath(id string) string {
	return filepath.Join(s.root, "sessions", id+".json")
}

// BadRowsPath is the quarantine file for a session.
func (s *Store) BadRowsPath(id string) string {
	return filepath.Join(s.root, "badrows", id+".json")
}

// SaveSession atomically writes the session archive (write-then-rename).
func (s *Store) SaveSession(session *model.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.SessionPath(session.ID), session)
}

// LoadSession reads an archived session.
func (s *Store) LoadSession(id string) (*model.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.SessionPath(id))
	if err != nil {
		return nil, err
	}
	var session model.Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("decode session %s: %w", id, err)
	}
	return &session, nil
}

// ListSessions returns archived sessions ordered by creation time.
func (s *Store) ListSessions() ([]*model.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(filepath.Join(s.root, "sessions"))
	if err != nil {
		return nil, err
	}
	out := make([]*model.Session, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.root, "sessions", entry.Name()))
		if err != nil {
			return nil, err
		}
		var session model.Session
		if err := json.Unmarshal(data, &session); err != nil {
			return nil, err
		}
		out = append(out, &session)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// SaveBadRows archives quarantined rows separately from the session trail.
func (s *Store) SaveBadRows(id string, rows []model.BadRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.BadRowsPath(id), rows)
}

// LoadBadRows reads the quarantine file.
func (s *Store) LoadBadRows(id string) ([]model.BadRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.BadRowsPath(id))
	if err != nil {
		return nil, err
	}
	var rows []model.BadRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	return rows, nil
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
