// Package store 以内存索引提供并发安全访问，并把全部状态原子写入 JSON 文件。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"covergrid/internal/domain"
)

const stateFile = "state.json"

// ErrNotFound 表示请求的运行或快照不存在。
var ErrNotFound = errors.New("store: not found")

type persisted struct {
	Runs          []domain.Run                    `json:"runs"`
	Snapshots     []*domain.CoverageSnapshot      `json:"snapshots"`
	Plans         map[string]*domain.SamplingPlan `json:"plans"`
	SourceReports map[string]*domain.SourceReport `json:"sourceReports"`
	Deliveries    []domain.DeliveryRecord         `json:"deliveries"`
	NextNumber    int                             `json:"nextNumber"`
}

// Store 保存运行、快照、计划、来源报告与投递记录。
type Store struct {
	mu            sync.RWMutex
	dir           string
	runs          map[string]domain.Run
	snapshots     map[string]*domain.CoverageSnapshot
	plans         map[string]*domain.SamplingPlan
	sourceReports map[string]*domain.SourceReport
	deliveries    []domain.DeliveryRecord
	runOrder      []string
	nextNumber    int
}

// New 创建存储目录或从 state.json 恢复状态。
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create dir: %w", err)
	}
	s := &Store{
		dir:           dir,
		runs:          map[string]domain.Run{},
		snapshots:     map[string]*domain.CoverageSnapshot{},
		plans:         map[string]*domain.SamplingPlan{},
		sourceReports: map[string]*domain.SourceReport{},
		nextNumber:    1,
	}
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read state: %w", err)
	}
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("store: decode state: %w", err)
	}
	for _, run := range p.Runs {
		s.runs[run.RunID] = run
		s.runOrder = append(s.runOrder, run.RunID)
	}
	for _, snap := range p.Snapshots {
		s.snapshots[snap.RunID] = snap
	}
	if p.Plans != nil {
		s.plans = p.Plans
	}
	if p.SourceReports != nil {
		s.sourceReports = p.SourceReports
	}
	s.deliveries = p.Deliveries
	if p.NextNumber > 0 {
		s.nextNumber = p.NextNumber
	}
	return s, nil
}

// NextRunNumber 返回下一个运行编号并推进计数器。
func (s *Store) NextRunNumber() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.nextNumber
	s.nextNumber++
	return n
}

// SaveRun 保存一次采样运行及其快照、来源报告。
func (s *Store) SaveRun(run domain.Run, snap *domain.CoverageSnapshot, sources *domain.SourceReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.runs[run.RunID]; !exists {
		s.runOrder = append(s.runOrder, run.RunID)
	}
	s.runs[run.RunID] = run
	s.snapshots[run.RunID] = snap
	s.sourceReports[run.RunID] = sources
	return s.persistLocked()
}

// SavePlan 保存某轮运行对应的下一轮采样计划。
func (s *Store) SavePlan(plan *domain.SamplingPlan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans[plan.RunID] = plan
	return s.persistLocked()
}

// AppendDelivery 追加一条投递记录并持久化。
func (s *Store) AppendDelivery(rec domain.DeliveryRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deliveries = append(s.deliveries, rec)
	return s.persistLocked()
}

// GetRun 读取一次运行。
func (s *Store) GetRun(runID string) (domain.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.runs[runID]
	if !ok {
		return domain.Run{}, ErrNotFound
	}
	return run, nil
}

// GetSnapshot 读取一次运行的覆盖快照。
func (s *Store) GetSnapshot(runID string) (*domain.CoverageSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap, ok := s.snapshots[runID]
	if !ok {
		return nil, ErrNotFound
	}
	return snap, nil
}

// GetPlan 读取某轮运行生成的采样计划。
func (s *Store) GetPlan(runID string) (*domain.SamplingPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan, ok := s.plans[runID]
	if !ok {
		return nil, ErrNotFound
	}
	return plan, nil
}

// GetSourceReport 读取来源报告。
func (s *Store) GetSourceReport(runID string) (*domain.SourceReport, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	report, ok := s.sourceReports[runID]
	if !ok {
		return nil, ErrNotFound
	}
	return report, nil
}

// ListRuns 按运行编号顺序返回全部运行编号。
func (s *Store) ListRuns() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.runOrder))
	copy(out, s.runOrder)
	sort.Strings(out)
	return out
}

// SnapshotsInOrder 按运行编号顺序返回全部快照（用于历史链分析）。
func (s *Store) SnapshotsInOrder() []*domain.CoverageSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, len(s.runOrder))
	copy(ids, s.runOrder)
	sort.Strings(ids)
	out := make([]*domain.CoverageSnapshot, 0, len(ids))
	for _, id := range ids {
		if snap, ok := s.snapshots[id]; ok {
			out = append(out, snap)
		}
	}
	return out
}

// Deliveries 返回全部投递记录的副本。
func (s *Store) Deliveries() []domain.DeliveryRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.DeliveryRecord, len(s.deliveries))
	copy(out, s.deliveries)
	return out
}

func (s *Store) persistLocked() error {
	p := persisted{
		Snapshots:     make([]*domain.CoverageSnapshot, 0, len(s.snapshots)),
		Plans:         s.plans,
		SourceReports: s.sourceReports,
		Deliveries:    s.deliveries,
		NextNumber:    s.nextNumber,
	}
	ids := make([]string, len(s.runOrder))
	copy(ids, s.runOrder)
	sort.Strings(ids)
	for _, id := range ids {
		if run, ok := s.runs[id]; ok {
			p.Runs = append(p.Runs, run)
		}
		if snap, ok := s.snapshots[id]; ok {
			p.Snapshots = append(p.Snapshots, snap)
		}
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode state: %w", err)
	}
	path := filepath.Join(s.dir, stateFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("store: write state: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("store: rename state: %w", err)
	}
	return nil
}
