package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Store struct {
	Dir string
}

type StoredRecord struct {
	QueryID   string    `json:"queryId"`
	File      string    `json:"file"`
	VersionID string    `json:"versionId"`
	Target    string    `json:"target"`
	Answer    string    `json:"answer"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewStore(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "artifacts/queries"
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create archive directory: %w", err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	return &Store{Dir: abs}, nil
}

func (s *Store) Save(record *QueryRecord) (string, error) {
	if record == nil {
		return "", fmt.Errorf("nil query record")
	}
	if err := validateID(record.QueryID); err != nil {
		return "", err
	}
	if record.ArchiveVersion == "" {
		record.ArchiveVersion = ArchiveVersion
	}
	path := filepath.Join(s.Dir, record.QueryID+".json")
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("archive %s already exists", record.QueryID)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode query record: %w", err)
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(s.Dir, ".query-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Store) Load(queryID string) (*QueryRecord, error) {
	if err := validateID(strings.TrimSuffix(queryID, ".json")); err != nil {
		return nil, err
	}
	path := filepath.Join(s.Dir, strings.TrimSuffix(queryID, ".json")+".json")
	return LoadPath(path)
}

func LoadPath(path string) (*QueryRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var record QueryRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, fmt.Errorf("decode query archive %s: %w", path, err)
	}
	if record.QueryID == "" {
		return nil, fmt.Errorf("query archive %s has no queryId", path)
	}
	return &record, nil
}

func (s *Store) List() ([]StoredRecord, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var out []StoredRecord
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		record, err := LoadPath(filepath.Join(s.Dir, entry.Name()))
		if err != nil {
			continue
		}
		out = append(out, StoredRecord{
			QueryID: record.QueryID, File: entry.Name(), VersionID: record.VersionID,
			Target: record.Target, Answer: record.Answer.String(), CreatedAt: record.CreatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].QueryID < out[j].QueryID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func validateID(id string) error {
	if id == "" {
		return fmt.Errorf("query id is empty")
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("query id %q is not a safe file name", id)
	}
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			continue
		}
		return fmt.Errorf("query id %q contains an unsafe character", id)
	}
	return nil
}
