package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Version 记录一次格式化或人工修订的完整快照，历史版本全部保留。
type Version struct {
	Version     int    `json:"version"`
	Raw         string `json:"raw"`
	Localized   string `json:"localized"`
	MatchedRule string `json:"matchedRule"`
	Manual      bool   `json:"manual"`
	Reason      string `json:"reason"`
	CreatedAt   string `json:"createdAt"`
}

// Entry 是一个待本地化字段的全部状态，含完整版本链。
type Entry struct {
	ID       string    `json:"id"`
	Locale   string    `json:"locale"`
	Kind     string    `json:"kind"`
	Current  int       `json:"current"`
	Versions []Version `json:"versions"`
}

// Store 是落盘到 JSON 文件的条目仓库。
type Store struct {
	path    string
	entries map[string]*Entry
}

// Open 读取已有数据文件；文件不存在时返回空仓库。
func Open(path string) (*Store, error) {
	s := &Store{path: path, entries: map[string]*Entry{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []*Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse store %s: %w", path, err)
	}
	for _, e := range entries {
		s.entries[e.ID] = e
	}
	return s, nil
}

// Get 返回条目副本视图（内部指针，调用方不应越权改写）。
func (s *Store) Get(id string) (*Entry, bool) {
	e, ok := s.entries[id]
	return e, ok
}

// All 返回全部条目。
func (s *Store) All() []*Entry {
	out := make([]*Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e)
	}
	return out
}

// Latest 返回条目当前版本；无任何版本时返回错误。
func (s *Store) Latest(id string) (Version, error) {
	e, ok := s.entries[id]
	if !ok || len(e.Versions) == 0 {
		return Version{}, errors.New("no versions for entry: " + id)
	}
	return e.Versions[e.Current-1], nil
}

// Save 原子写盘：先写临时文件再 rename，避免半成品 JSON。
func (s *Store) Save() error {
	entries := s.All()
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
