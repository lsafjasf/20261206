package docindex

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Store persists index state, manual ordering and historical snapshots as
// JSON files under a data directory.
type Store struct {
	Dir string
}

func NewStore(dir string) *Store { return &Store{Dir: dir} }

func (s *Store) statePath() string   { return filepath.Join(s.Dir, "state.json") }
func (s *Store) orderPath() string   { return filepath.Join(s.Dir, "manual_order.json") }
func (s *Store) snapshotDir() string { return filepath.Join(s.Dir, "snapshots") }

// SaveState writes the full index (chapters, statuses, processing states).
func (s *Store) SaveState(ix *Index) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return writeJSON(s.statePath(), ix)
}

// LoadState restores the index; a missing file yields an empty index.
func (s *Store) LoadState() (*Index, error) {
	ix := NewIndex()
	data, err := os.ReadFile(s.statePath())
	if os.IsNotExist(err) {
		return ix, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, ix); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	return ix, nil
}

// SaveManualOrder records a human-defined ordering.
func (s *Store) SaveManualOrder(ids []string) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return writeJSON(s.orderPath(), map[string]any{
		"order":      ids,
		"updated_at": time.Now().UTC(),
	})
}

// LoadManualOrder returns the recorded human ordering, nil if none.
func (s *Store) LoadManualOrder() ([]string, error) {
	data, err := os.ReadFile(s.orderPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec struct {
		Order []string `json:"order"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("decode manual order: %w", err)
	}
	return rec.Order, nil
}

// Snapshot archives the current index as a timestamped JSON file and keeps
// every previous snapshot untouched.
func (s *Store) Snapshot(ix *Index) (string, error) {
	if err := os.MkdirAll(s.snapshotDir(), 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("index_%s.json", time.Now().UTC().Format("20060102T150405.000000000"))
	path := filepath.Join(s.snapshotDir(), name)
	if err := writeJSON(path, ix); err != nil {
		return "", err
	}
	return name, nil
}

// Snapshots lists archived snapshot file names, oldest first.
func (s *Store) Snapshots() ([]string, error) {
	entries, err := os.ReadDir(s.snapshotDir())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func writeJSON(path string, v any) error {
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
