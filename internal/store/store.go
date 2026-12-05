package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"arbiter/internal/domain"
)

var (
	ErrNotFound = errors.New("store: not found")
)

const (
	stateFile  = "state.json"
	outboxFile = "outbox.json"
)

type snapshot struct {
	Items    map[string]*domain.Item    `json:"items"`
	Sessions map[string]*domain.Session `json:"sessions"`
	Outbox   []domain.OutboxEntry       `json:"outbox"`
	Counter  uint64                     `json:"counter"`
}

// Store 以内存索引提供并发安全访问，并把状态原子写入 JSON 文件。
type Store struct {
	mu       sync.RWMutex
	dir      string
	items    map[string]*domain.Item
	sessions map[string]*domain.Session
	outbox   []domain.OutboxEntry
	counter  uint64
}

// KeyOf 返回仲裁项的稳定存储键。
func KeyOf(k domain.ChainKey) string {
	return k.ClaimID + "|" + k.CitationID + "|" + k.AnnotationVer
}

// New 创建或恢复存储。
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create dir: %w", err)
	}
	s := &Store{
		dir:      dir,
		items:    map[string]*domain.Item{},
		sessions: map[string]*domain.Session{},
	}
	path := filepath.Join(dir, stateFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read state: %w", err)
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("store: decode state: %w", err)
	}
	if snap.Items != nil {
		s.items = snap.Items
	}
	if snap.Sessions != nil {
		s.sessions = snap.Sessions
	}
	s.outbox = snap.Outbox
	s.counter = snap.Counter
	return s, nil
}

// NewID 生成带前缀的进程内唯一 ID。
func (s *Store) NewID(prefix string) string {
	n := atomic.AddUint64(&s.counter, 1)
	return prefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatUint(n, 36)
}

// Dir 返回持久化目录。
func (s *Store) Dir() string { return s.dir }

// View 在读锁下执行只读操作。
func (s *Store) View(fn func(items map[string]*domain.Item, sessions map[string]*domain.Session, outbox []domain.OutboxEntry)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.items, s.sessions, s.outbox)
}

// Update 在写锁下执行变更并原子持久化；fn 返回错误则不写盘。
func (s *Store) Update(fn func(tx *Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := &Tx{s: s}
	if err := fn(tx); err != nil {
		return err
	}
	if err := s.persistLocked(); err != nil {
		return err
	}
	return s.flushOutbox()
}

func (s *Store) persistLocked() error {
	snap := snapshot{
		Items:    s.items,
		Sessions: s.sessions,
		Outbox:   s.outbox,
		Counter:  atomic.LoadUint64(&s.counter),
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode state: %w", err)
	}
	return atomicWrite(filepath.Join(s.dir, stateFile), data)
}

func (s *Store) flushOutbox() error {
	if len(s.outbox) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(s.outbox, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode outbox: %w", err)
	}
	return atomicWrite(filepath.Join(s.dir, outboxFile), append(data, '\n'))
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("store: write temp file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("store: rename: %w", err)
	}
	return nil
}
