package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"incidentkb/internal/incident"
)

// FileStore 把回执、来源快照与误匹配标记以 JSON 文件落盘。
type FileStore struct {
	mu        sync.Mutex
	dataDir   string
	casesFile string
}

func NewFileStore(dataDir, casesFile string) *FileStore {
	return &FileStore{dataDir: dataDir, casesFile: casesFile}
}

// LoadCases 从本地 mock JSON 读取案例库。
func (s *FileStore) LoadCases() ([]incident.IncidentCase, error) {
	raw, err := os.ReadFile(s.casesFile)
	if err != nil {
		return nil, fmt.Errorf("读取案例库失败: %w", err)
	}
	var cases []incident.IncidentCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		return nil, fmt.Errorf("解析案例库失败: %w", err)
	}
	return cases, nil
}

// SaveReceipt 原子写入回执 JSON，避免进程中断产生半文件。
func (s *FileStore) SaveReceipt(rc incident.Receipt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.dataDir, "receipts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeJSONAtomic(filepath.Join(dir, rc.ID+".json"), rc)
}

// ReadReceipt 按 ID 读取回执。
func (s *FileStore) ReadReceipt(id string) (incident.Receipt, error) {
	var rc incident.Receipt
	path := filepath.Join(s.dataDir, "receipts", id+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rc, fmt.Errorf("回执 %s 不存在", id)
		}
		return rc, err
	}
	err = json.Unmarshal(raw, &rc)
	return rc, err
}

// ListReceipts 列出全部回执 ID。
func (s *FileStore) ListReceipts() ([]string, error) {
	dir := filepath.Join(s.dataDir, "receipts")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			ids = append(ids, e.Name()[:len(e.Name())-5])
		}
	}
	return ids, nil
}

// writeJSONAtomic 先写临时文件再 rename，保证落盘原子性。
func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
