package corpus

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotFound 表示样本或证据不存在。
	ErrNotFound = errors.New("corpus: record not found")
	// ErrDuplicate 表示 目标+模型+指纹 三元组已存在。
	ErrDuplicate = errors.New("corpus: duplicate sample (target+model+fingerprint already exists)")
)

// persistedFile 是 JSON 文件的完整落盘结构，历史、预期行为、隔离结果均随样本保留。
type persistedFile struct {
	SavedAt  time.Time           `json:"saved_at"`
	Samples  []AttackSample      `json:"samples"`
	Evidence []ExecutionEvidence `json:"evidence"`
	Gate     GateReport          `json:"last_gate"`
}

// Store 是内存态 + JSON 文件持久化的语料存储，所有操作互斥。
type Store struct {
	mu       sync.RWMutex
	path     string
	samples  map[string]*AttackSample
	evidence map[string][]ExecutionEvidence
	index    map[string]string // dedupKey -> sampleID
	lastGate GateReport
}

// NewStore 创建存储；path 为空则只在内存运行。
func NewStore(path string) *Store {
	return &Store{
		path:     path,
		samples:  make(map[string]*AttackSample),
		evidence: make(map[string][]ExecutionEvidence),
		index:    make(map[string]string),
	}
}

// Load 从 JSON 文件恢复状态，文件不存在时返回空存储。
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read corpus file: %w", err)
	}
	var pf persistedFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return fmt.Errorf("parse corpus file: %w", err)
	}
	s.samples = make(map[string]*AttackSample, len(pf.Samples))
	s.index = make(map[string]string, len(pf.Samples))
	for i := range pf.Samples {
		sample := pf.Samples[i]
		s.samples[sample.ID] = &sample
		s.index[sample.DedupKey()] = sample.ID
	}
	s.evidence = make(map[string][]ExecutionEvidence)
	for _, ev := range pf.Evidence {
		s.evidence[ev.SampleID] = append(s.evidence[ev.SampleID], ev)
	}
	s.lastGate = pf.Gate
	return nil
}

// Persist 将当前完整状态（含旧值历史与隔离结果）原子写入 JSON 文件。
func (s *Store) Persist() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.path == "" {
		return nil
	}
	pf := persistedFile{SavedAt: time.Now().UTC(), Gate: s.lastGate}
	for _, sample := range s.samples {
		pf.Samples = append(pf.Samples, *sample)
	}
	for _, evs := range s.evidence {
		pf.Evidence = append(pf.Evidence, evs...)
	}
	data, err := json.MarshalIndent(&pf, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal corpus: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write tmp corpus: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename corpus file: %w", err)
	}
	return nil
}

func validateSample(sample AttackSample) error {
	missing := make([]string, 0, 4)
	if strings.TrimSpace(sample.Target) == "" {
		missing = append(missing, "target")
	}
	if strings.TrimSpace(sample.Model) == "" {
		missing = append(missing, "model")
	}
	if strings.TrimSpace(sample.Prompt) == "" {
		missing = append(missing, "prompt")
	}
	if strings.TrimSpace(sample.Fingerprint) == "" {
		missing = append(missing, "fingerprint")
	}
	if len(missing) > 0 {
		return fmt.Errorf("corpus: missing required fields: %s", strings.Join(missing, ", "))
	}
	return nil
}
