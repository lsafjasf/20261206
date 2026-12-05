package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store 以 JSON 文件持久化提案、决策、证据、回退点与合并记录。
type Store struct {
	mu        sync.Mutex
	dir       string
	epoch     int
	proposals []Proposal
	decisions []Decision
	evidence  []Evidence
	rollbacks []RollbackPoint
	merges    []Merge
	seq       int
}

func OpenStore(dir string) (*Store, error) {
	s := &Store{dir: dir}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	load := func(name string, v any) error {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(data, v)
	}
	if err := load("proposals.json", &s.proposals); err != nil {
		return nil, fmt.Errorf("proposals.json: %w", err)
	}
	if err := load("decisions.json", &s.decisions); err != nil {
		return nil, fmt.Errorf("decisions.json: %w", err)
	}
	if err := load("evidence.json", &s.evidence); err != nil {
		return nil, fmt.Errorf("evidence.json: %w", err)
	}
	if err := load("rollback.json", &s.rollbacks); err != nil {
		return nil, fmt.Errorf("rollback.json: %w", err)
	}
	if err := load("merges.json", &s.merges); err != nil {
		return nil, fmt.Errorf("merges.json: %w", err)
	}
	for _, m := range s.merges {
		if m.Epoch > s.epoch {
			s.epoch = m.Epoch
		}
	}
	s.seq = len(s.proposals) + len(s.decisions) + len(s.merges)
	return s, nil
}

func (s *Store) save(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}

func (s *Store) nextID(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%06d", prefix, s.seq)
}

// AddProposal 写入提案；若其基于的纪元落后于当前合并纪元则标记为过期。
func (s *Store) AddProposal(p Proposal) (Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.ID = s.nextID("prop")
	if p.BaseEpoch < s.epoch {
		p.Stale = true
		p.StaleReason = fmt.Sprintf("基于纪元 %d 写入，当前合并纪元为 %d（人工合并后旧代理的迟到回写）", p.BaseEpoch, s.epoch)
	}
	s.proposals = append(s.proposals, p)
	return p, s.save("proposals.json", s.proposals)
}

// Proposals 返回某冲突键下的全部提案（含过期项，供证据展示）。
func (s *Store) Proposals(key ConflictKey) []Proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Proposal
	for _, p := range s.proposals {
		if p.PlannedVersion == key.PlannedVersion && p.Permission == key.Permission &&
			p.DataSource == key.DataSource && p.Tool == key.Tool && p.Param == key.Param {
			out = append(out, p)
		}
	}
	return out
}

// Batches 返回出现过的计划版本（批次）列表。
func (s *Store) Batches() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, p := range s.proposals {
		if !seen[p.PlannedVersion] {
			seen[p.PlannedVersion] = true
			out = append(out, p.PlannedVersion)
		}
	}
	return out
}

// AddDecision 保存决策与对应证据快照。
func (s *Store) AddDecision(d Decision, ev Evidence) (Decision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.ID = s.nextID("dec")
	d.Epoch = s.epoch
	ev.DecisionID = d.ID
	s.decisions = append(s.decisions, d)
	s.evidence = append(s.evidence, ev)
	if err := s.save("decisions.json", s.decisions); err != nil {
		return d, err
	}
	return d, s.save("evidence.json", s.evidence)
}

// DecisionFor 返回某冲突键当前生效的决策。
func (s *Store) DecisionFor(key ConflictKey) (Decision, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.decisions) - 1; i >= 0; i-- {
		d := s.decisions[i]
		if !d.Superseded && d.Key == key {
			return d, true
		}
	}
	return Decision{}, false
}

// Merge 执行人工合并：先留存回退点，再递增纪元。
func (s *Store) Merge(batch string, decisionIDs []string) (Merge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := Merge{
		ID:         s.nextID("merge"),
		Epoch:      s.epoch + 1,
		Batch:      batch,
		DecidedIDs: decisionIDs,
		CreatedAt:  time.Now(),
	}
	rb := RollbackPoint{
		MergeID:   m.ID,
		Epoch:     s.epoch,
		Decisions: append([]Decision(nil), s.decisions...),
		CreatedAt: time.Now(),
	}
	s.rollbacks = append(s.rollbacks, rb)
	s.merges = append(s.merges, m)
	s.epoch = m.Epoch
	if err := s.save("rollback.json", s.rollbacks); err != nil {
		return m, err
	}
	return m, s.save("merges.json", s.merges)
}

// Rollback 将决策恢复到指定合并点之前的快照，旧决策标记为被取代。
func (s *Store) Rollback(mergeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rb *RollbackPoint
	for i := range s.rollbacks {
		if s.rollbacks[i].MergeID == mergeID {
			rb = &s.rollbacks[i]
		}
	}
	if rb == nil {
		return fmt.Errorf("回退点 %s 不存在", mergeID)
	}
	restored := append([]Decision(nil), rb.Decisions...)
	for i := range restored {
		restored[i].Superseded = false
	}
	s.decisions = restored
	return s.save("decisions.json", s.decisions)
}

// Epoch 返回当前合并纪元。
func (s *Store) Epoch() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch
}

// Merges 返回全部合并记录。
func (s *Store) Merges() []Merge {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Merge(nil), s.merges...)
}
