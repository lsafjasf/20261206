package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"alertmerge/internal/domain"
)

// Batch 是一次持久化的批次，包含三类记录。
type Batch struct {
	ID            string                      `json:"id"`
	FlushedAt     time.Time                   `json:"flushedAt"`
	Notifications []domain.NotificationRecord `json:"notifications"`
	Owners        []domain.OwnerRecord        `json:"owners"`
	Closures      []domain.ClosureRecord      `json:"closures"`
}

// Store 把记录按批次追加为 JSON 文件，文件名带批次序号。
type Store struct {
	mu  sync.Mutex
	dir string
	seq int
	now func() time.Time
}

func New(dir string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return &Store{dir: dir, now: now}, nil
}

// Pending 累积一次业务操作产生的记录，随后整体刷盘。
type Pending struct {
	Notifications []domain.NotificationRecord
	Owners        []domain.OwnerRecord
	Closures      []domain.ClosureRecord
}

// Flush 将待写记录作为一个批次原子写入 JSON 文件。
func (s *Store) Flush(p Pending) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	batch := Batch{
		ID:            fmt.Sprintf("batch-%04d", s.seq),
		FlushedAt:     s.now(),
		Notifications: append([]domain.NotificationRecord(nil), p.Notifications...),
		Owners:        append([]domain.OwnerRecord(nil), p.Owners...),
		Closures:      append([]domain.ClosureRecord(nil), p.Closures...),
	}
	if batch.Notifications == nil {
		batch.Notifications = []domain.NotificationRecord{}
	}
	if batch.Owners == nil {
		batch.Owners = []domain.OwnerRecord{}
	}
	if batch.Closures == nil {
		batch.Closures = []domain.ClosureRecord{}
	}
	for i := range batch.Notifications {
		batch.Notifications[i].ID = fmt.Sprintf("notif-%04d-%d", s.seq, i+1)
		batch.Notifications[i].BatchID = batch.ID
	}
	for i := range batch.Owners {
		batch.Owners[i].ID = fmt.Sprintf("owner-%04d-%d", s.seq, i+1)
		batch.Owners[i].BatchID = batch.ID
	}
	for i := range batch.Closures {
		batch.Closures[i].ID = fmt.Sprintf("close-%04d-%d", s.seq, i+1)
		batch.Closures[i].BatchID = batch.ID
	}

	name := filepath.Join(s.dir, batch.ID+".json")
	tmp := name + ".tmp"
	data, err := json.MarshalIndent(batch, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal batch: %w", err)
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", fmt.Errorf("write batch: %w", err)
	}
	if err := os.Rename(tmp, name); err != nil {
		return "", fmt.Errorf("commit batch: %w", err)
	}
	return batch.ID, nil
}

// ReadBatches 读回全部批次文件，按文件名排序。
func (s *Store) ReadBatches() ([]Batch, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read data dir: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	batches := make([]Batch, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		var batch Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		batches = append(batches, batch)
	}
	return batches, nil
}
