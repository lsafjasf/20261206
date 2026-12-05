package taskstore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrNotFound 表示任务状态文件不存在。
var ErrNotFound = errors.New("task state not found")

// Store 基于 JSON 文件保存任务状态，所有变更经过同一把锁串行化，
// 状态文件以「临时文件 + 原子重命名」写入，避免读到半截 JSON。
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore 在 dir 下创建存储目录。
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) statePath(taskID string) string {
	return filepath.Join(s.dir, taskID+".json")
}

func (s *Store) receiptPath(taskID string) string {
	return filepath.Join(s.dir, taskID+"-receipts.jsonl")
}

// Load 读取任务状态；文件不存在时返回 ErrNotFound。
func (s *Store) Load(taskID string) (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(taskID)
}

func (s *Store) loadLocked(taskID string) (*State, error) {
	data, err := os.ReadFile(s.statePath(taskID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	if st.SeenRequests == nil {
		st.SeenRequests = map[string]int64{}
	}
	return &st, nil
}

// Create 写入初始状态；已存在则返回错误。
func (s *Store) Create(st *State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.statePath(st.TaskID)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("task %s already exists", st.TaskID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat state: %w", err)
	}
	return s.persistLocked(st)
}

// Mutate 在一次串行事务中读取状态、执行变更并落盘。
// fn 内对状态的修改要么整体持久化，要么（返回 error 时）整体丢弃。
func (s *Store) Mutate(taskID string, fn func(*State) error) (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(taskID)
	if err != nil {
		return nil, err
	}
	beforeCount := len(st.Receipts)
	if err := fn(st); err != nil {
		return nil, err
	}
	if err := s.persistLocked(st); err != nil {
		return nil, err
	}
	// 仅追加本次事务新产生的回执到 JSONL 审计文件。
	if err := s.appendReceiptsLocked(st, beforeCount); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Store) persistLocked(st *State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	tmp := s.statePath(st.TaskID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := os.Rename(tmp, s.statePath(st.TaskID)); err != nil {
		return fmt.Errorf("rename state: %w", err)
	}
	return nil
}

func (s *Store) appendReceiptsLocked(st *State, beforeCount int) error {
	path := s.receiptPath(st.TaskID)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open receipts: %w", err)
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for i := beforeCount; i < len(st.Receipts); i++ {
		r := &st.Receipts[i]
		if err := enc.Encode(r); err != nil {
			return fmt.Errorf("encode receipt: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("flush receipts: %w", err)
	}
	return f.Sync()
}
