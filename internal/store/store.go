// Package store 负责把任务、计划、问题、回执、差异与证据留存到 JSON 文件。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

var ErrNotFound = errors.New("record not found")

// Store 以每个资源一个 JSON 文件的方式持久化；回执使用 JSON Lines 追加。
type Store struct {
	dir string
}

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

// loadJSON 读取 JSON 数组文件；文件不存在时返回空切片。
func loadJSON[T any](s *Store, name string) ([]T, error) {
	data, err := os.ReadFile(s.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	var items []T
	if len(data) == 0 {
		return items, nil
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("decode %s: %w", name, err)
	}
	return items, nil
}

func saveJSON[T any](s *Store, name string, items []T) error {
	if items == nil {
		items = []T{}
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path(name + ".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(name))
}

func (s *Store) SaveTasks(v any) error     { return s.saveAny("tasks.json", v) }
func (s *Store) SavePlans(v any) error     { return s.saveAny("plans.json", v) }
func (s *Store) SaveQuestions(v any) error { return s.saveAny("questions.json", v) }
func (s *Store) SaveBatches(v any) error   { return s.saveAny("batches.json", v) }
func (s *Store) SaveDiffs(v any) error     { return s.saveAny("diffs.json", v) }
func (s *Store) SaveEvidence(v any) error  { return s.saveAny("evidence.json", v) }

func (s *Store) saveAny(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path(name + ".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(name))
}

// AppendReceipt 以 JSON Lines 形式追加一条回执。
func (s *Store) AppendReceipt(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path("receipts.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// Generic 读取助手，按资源名加载并返回解码后的切片。
func LoadFile[T any](s *Store, name string) ([]T, error) { return loadJSON[T](s, name) }

func SaveFile[T any](s *Store, name string, items []T) error { return saveJSON(s, name, items) }

// UniqueID 在已有序号基础上生成递增数字 ID。
func NextSeq(existing []int) int {
	if len(existing) == 0 {
		return 1
	}
	return slices.Max(existing) + 1
}
