package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// JSONStore writes one immutable file per version and a latest.json pointer.
type JSONStore struct {
	Dir string
}

func NewJSONStore(dir string) (*JSONStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	return &JSONStore{Dir: dir}, nil
}

func (s *JSONStore) Path(version int) string {
	return filepath.Join(s.Dir, fmt.Sprintf("snapshot-%06d.json", version))
}

func (s *JSONStore) latestPath() string {
	return filepath.Join(s.Dir, "latest.json")
}

func (s *JSONStore) Save(snap *Snapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(s.Path(snap.Version), data); err != nil {
		return err
	}
	pointer := []byte(fmt.Sprintf(`{"version":%d,"file":%q}`, snap.Version,
		filepath.Base(s.Path(snap.Version))))
	return atomicWrite(s.latestPath(), pointer)
}

func (s *JSONStore) Load() (*Snapshot, error) {
	pointerData, err := os.ReadFile(s.latestPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.loadHighest()
		}
		return nil, err
	}
	var pointer struct {
		Version int    `json:"version"`
		File    string `json:"file"`
	}
	if err := json.Unmarshal(pointerData, &pointer); err != nil {
		return nil, fmt.Errorf("decode latest pointer: %w", err)
	}
	return s.loadFile(filepath.Join(s.Dir, pointer.File))
}

// LoadVersion reads one immutable snapshot file by version.
func (s *JSONStore) LoadVersion(version int) (*Snapshot, error) {
	return s.loadFile(s.Path(version))
}

func (s *JSONStore) loadHighest() (*Snapshot, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var versions []int
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "snapshot-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(name, "snapshot-"), ".json")
		if v, err := strconv.Atoi(raw); err == nil {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return nil, nil
	}
	sort.Ints(versions)
	return s.loadFile(s.Path(versions[len(versions)-1]))
}

func (s *JSONStore) loadFile(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &snap, nil
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
