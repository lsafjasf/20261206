package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"regionpolicy/internal/domain"
)

const (
	snapshotDir       = "archive/snapshots"
	conflictDir       = "archive/conflicts"
	stateFile         = "policy.state.json"
	snapshotIndexPath = "archive/snapshots/index.json"
	conflictIndexPath = "archive/conflicts/index.json"
	invalidationFile  = "archive/invalidations.json"
)

type Store struct {
	root string
	mu   sync.RWMutex
}

func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, domain.NewValidationError("归档目录不能为空")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, directory := range []string{absolute, filepath.Join(absolute, snapshotDir), filepath.Join(absolute, conflictDir)} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			return nil, fmt.Errorf("创建归档目录 %s: %w", directory, err)
		}
	}
	return &Store{root: absolute}, nil
}

func (s *Store) Root() string { return s.root }

func safeName(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || filepath.IsAbs(id) ||
		strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return domain.NewValidationError("非法归档 ID: %q", id)
	}
	return nil
}

func atomicWriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".json-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempName)
		}
	}()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readJSON(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("解析 JSON %s: %w", path, err)
	}
	return nil
}

func (s *Store) SavePolicyState(policy domain.Policy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return atomicWriteJSON(filepath.Join(s.root, stateFile), policy)
}

func (s *Store) LoadPolicyState() (*domain.Policy, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := filepath.Join(s.root, stateFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	var policy domain.Policy
	if err := readJSON(path, &policy); err != nil {
		return nil, false, err
	}
	return &policy, true, nil
}

func (s *Store) SaveInvalidation(record domain.Invalidation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.root, invalidationFile)
	records := make([]domain.Invalidation, 0)
	if _, err := os.Stat(path); err == nil {
		if err := readJSON(path, &records); err != nil {
			return err
		}
	}
	for _, existing := range records {
		if existing.ID == record.ID {
			return nil
		}
	}
	records = append(records, record)
	return atomicWriteJSON(path, records)
}

func (s *Store) ListInvalidations() ([]domain.Invalidation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := filepath.Join(s.root, invalidationFile)
	records := make([]domain.Invalidation, 0)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return records, nil
	} else if err != nil {
		return nil, err
	}
	if err := readJSON(path, &records); err != nil {
		return nil, err
	}
	return records, nil
}

func nowTimestamp() time.Time { return time.Now().UTC() }
