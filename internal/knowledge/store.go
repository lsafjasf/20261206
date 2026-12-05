package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	catalogFile = "catalog.json"
	answersFile = "answers.json"
	eventsFile  = "events.json"
	batchDir    = "batches"
)

type jsonStore struct {
	dir string
}

func newJSONStore(dir string) (*jsonStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, batchDir), 0o700); err != nil {
		return nil, fmt.Errorf("create batch directory: %w", err)
	}
	return &jsonStore{dir: dir}, nil
}

func (s *jsonStore) load(name string, dst any) (bool, error) {
	path := filepath.Join(s.dir, name)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("decode %s: %w", name, err)
	}
	return true, nil
}

func (s *jsonStore) save(name string, value any) error {
	path := filepath.Join(s.dir, name)
	return writeJSONAtomic(path, value)
}

func (s *jsonStore) saveBatch(batch Batch) error {
	if err := validateBatchID(batch.BatchID); err != nil {
		return err
	}
	path := filepath.Join(s.dir, batchDir, batch.BatchID+".json")
	return writeJSONAtomic(path, batch)
}

func (s *jsonStore) loadBatch(id string) (Batch, error) {
	if err := validateBatchID(id); err != nil {
		return Batch{}, err
	}
	var batch Batch
	raw, err := os.ReadFile(filepath.Join(s.dir, batchDir, id+".json"))
	if err != nil {
		return Batch{}, fmt.Errorf("read batch %s: %w", id, err)
	}
	if err := json.Unmarshal(raw, &batch); err != nil {
		return Batch{}, fmt.Errorf("decode batch %s: %w", id, err)
	}
	return batch, nil
}

func (s *jsonStore) loadBatches() ([]Batch, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, batchDir))
	if err != nil {
		return nil, fmt.Errorf("list batches: %w", err)
	}
	batches := make([]Batch, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		batch, err := s.loadBatch(id)
		if err != nil {
			return nil, err
		}
		batches = append(batches, batch)
	}
	return batches, nil
}

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(filepath.Dir(path), ".tmp-json-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("set temp file mode: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

func validateBatchID(id string) error {
	if len(id) == 0 || len(id) > 80 {
		return errors.New("batch_id must contain 1 to 80 characters")
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return errors.New("batch_id may only contain letters, digits, '.', '_' and '-'")
		}
	}
	if strings.Contains(id, "..") {
		return errors.New("batch_id must not contain '..'")
	}
	return nil
}
