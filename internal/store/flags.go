package store

import (
	"encoding/json"
	"os"
	"path/filepath"

	"incidentkb/internal/incident"
)

// SaveMismatch 追加一条误匹配标记并整体原子重写标记文件。
func (s *FileStore) SaveMismatch(flag incident.MismatchFlag) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	flags, err := s.listMismatchesLocked()
	if err != nil {
		return err
	}
	flags = append(flags, flag)
	path := filepath.Join(s.dataDir, "mismatch_flags.json")
	return writeJSONAtomic(path, flags)
}

// ListMismatches 读取全部误匹配标记。
func (s *FileStore) ListMismatches() ([]incident.MismatchFlag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listMismatchesLocked()
}

func (s *FileStore) listMismatchesLocked() ([]incident.MismatchFlag, error) {
	path := filepath.Join(s.dataDir, "mismatch_flags.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var flags []incident.MismatchFlag
	if err := json.Unmarshal(raw, &flags); err != nil {
		return nil, err
	}
	return flags, nil
}
