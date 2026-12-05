// Package store provides atomic JSON file persistence. Every write goes to a
// temp file in the same directory, is fsynced and then renamed over the
// target, so a crash never leaves a half-written JSON file.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrNotFound is returned when a persisted JSON file does not exist.
var ErrNotFound = errors.New("store: json file not found")

// Store is a directory of atomic JSON files.
type Store struct {
	dir string
}

// New creates (if needed) the data directory.
func New(dir string) (*Store, error) {
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create data dir %q: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// Dir returns the data directory.
func (s *Store) Dir() string { return s.dir }

// Path returns the absolute-ish path of a named JSON file.
func (s *Store) Path(name string) string {
	return filepath.Join(s.dir, name)
}

// ReadJSON decodes a named JSON file into dst. A missing file yields
// ErrNotFound (wrapping os.ErrNotExist).
func (s *Store) ReadJSON(name string, dst any) error {
	raw, err := os.ReadFile(s.Path(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		return fmt.Errorf("store: read %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("store: parse %s: %w", name, err)
	}
	return nil
}

// WriteJSONAtomic marshals v as indented JSON and atomically replaces name.
func (s *Store) WriteJSONAtomic(name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal %s: %w", name, err)
	}
	raw = append(raw, '\n')

	path := s.Path(name)
	tmp, err := os.CreateTemp(s.dir, "."+name+".tmp-*")
	if err != nil {
		return fmt.Errorf("store: create temp for %s: %w", name, err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("store: chmod temp for %s: %w", name, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("store: write temp for %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("store: sync temp for %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("store: close temp for %s: %w", name, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("store: rename %s: %w", name, err)
	}
	syncDir(s.dir)
	return nil
}

// syncDir fsyncs the directory so the rename is durable. Best effort: some
// filesystems do not support opening directories for sync.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}
