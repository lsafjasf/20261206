package calibration

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store loads and persists the JSON record files under a data directory.
type Store struct {
	dir string
	mu  sync.Mutex

	Models     ModelFile
	Thresholds ThresholdFile
	Judgments  JudgmentFile
	Labels     LabelFile
	Reviews    ReviewFile
}

func loadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func saveJSON(path string, v any) error {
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

// OpenStore reads every record file from dir; missing files start empty.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	s.Thresholds.Active = map[string]float64{}
	files := []struct {
		name string
		v    any
	}{
		{"models.json", &s.Models},
		{"thresholds.json", &s.Thresholds},
		{"judgments.json", &s.Judgments},
		{"labels.json", &s.Labels},
		{"reviews.json", &s.Reviews},
	}
	for _, f := range files {
		if err := loadJSON(filepath.Join(dir, f.name), f.v); err != nil {
			return nil, fmt.Errorf("load %s: %w", f.name, err)
		}
	}
	if s.Thresholds.Active == nil {
		s.Thresholds.Active = map[string]float64{}
	}
	return s, nil
}

// SaveAll persists every record file.
func (s *Store) SaveAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveAllLocked()
}

func (s *Store) saveAllLocked() error {
	files := []struct {
		name string
		v    any
	}{
		{"models.json", s.Models},
		{"thresholds.json", s.Thresholds},
		{"judgments.json", s.Judgments},
		{"labels.json", s.Labels},
		{"reviews.json", s.Reviews},
	}
	for _, f := range files {
		if err := saveJSON(filepath.Join(s.dir, f.name), f.v); err != nil {
			return fmt.Errorf("save %s: %w", f.name, err)
		}
	}
	return nil
}

// ActiveThreshold returns the active threshold for a model version.
func (s *Store) ActiveThreshold(version string) (float64, bool) {
	t, ok := s.Thresholds.Active[version]
	return t, ok
}
