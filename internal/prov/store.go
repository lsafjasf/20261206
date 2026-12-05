package prov

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Store persists the provenance state as JSON files under a root directory.
// Writes honor the configured file permission and fail if the current
// process cannot write the target directory.
type Store struct {
	mu   sync.Mutex
	root string
	perm fs.FileMode

	Artifacts  map[string]map[int]Artifact `json:"artifacts"`
	Executions map[string]Execution        `json:"executions"`
	Tasks      map[string]Task             `json:"tasks"`
	Relations  []VersionRelation           `json:"relations"`
	Receipts   []Receipt                   `json:"receipts"`
	Operations map[string]Operation        `json:"operations"`
	Snapshots  []Snapshot                  `json:"snapshots"`
	Seq        int                         `json:"seq"`
}

func OpenStore(root string, perm fs.FileMode) (*Store, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	probe, err := os.CreateTemp(root, ".probe-*")
	if err != nil {
		return nil, fmt.Errorf("store dir %s not writable with current permissions: %w", root, err)
	}
	probe.Close()
	os.Remove(probe.Name())

	s := &Store{
		root:       root,
		perm:       perm,
		Artifacts:  map[string]map[int]Artifact{},
		Executions: map[string]Execution{},
		Tasks:      map[string]Task{},
		Operations: map[string]Operation{},
	}
	data, err := os.ReadFile(s.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	return s, nil
}

func (s *Store) statePath() string { return filepath.Join(s.root, "state.json") }

// save writes the full state atomically with the configured permission.
func (s *Store) save() error {
	return s.writeJSON(s.statePath(), s)
}

// writeJSON writes v as indented JSON to path via a temp file + rename,
// applying the store's permission bits to the result.
func (s *Store) writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.root, ".tmp-*")
	if err != nil {
		return fmt.Errorf("write %s: current permissions deny create: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(s.perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("commit %s: %w", path, err)
	}
	return nil
}

// WriteReport persists a derived JSON report (version relations, missing
// evidence, snapshots) under the store root with current permissions.
func (s *Store) WriteReport(name string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(filepath.Join(s.root, name), v)
}

func (s *Store) nextID(prefix string) string {
	s.Seq++
	return fmt.Sprintf("%s-%06d", prefix, s.Seq)
}
