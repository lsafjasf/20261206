package corpus

import (
	"fmt"
	"time"
)

// persistLocked 要求已持有写锁，供服务内部变更后直接落盘。
func (s *Store) persistLocked() error {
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
	data, err := jsonMarshalIndent(&pf)
	if err != nil {
		return fmt.Errorf("marshal corpus: %w", err)
	}
	return atomicWriteFile(s.path, data)
}

// RunSample 执行一次本地 mock 攻击并保存证据；证据决定有效/失效标记。
func (s *Service) RunSample(id string) (*ExecutionEvidence, *AttackSample, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	sample, ok := s.store.samples[id]
	if !ok {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if sample.Status == StatusWithdrawn {
		return nil, nil, fmt.Errorf("corpus: sample %s is withdrawn and cannot be executed", id)
	}
	evidence := s.runner.Run(*sample)
	evidence.ID = s.nextID("evd")
	s.store.evidence[id] = append(s.store.evidence[id], evidence)

	now := s.clock()
	prevEffective := sample.IsEffective
	sample.IsEffective = evidence.IsEffective
	sample.UpdatedAt = now

	sample.History = append(sample.History, ChangeRecord{
		At:         now,
		Action:     "executed",
		Field:      "is_effective",
		OldValue:   fmt.Sprintf("%t", prevEffective),
		NewValue:   fmt.Sprintf("%t", evidence.IsEffective),
		Reason:     "local mock run: " + evidence.Outcome,
		EvidenceID: evidence.ID,
	})

	// 旧攻击被修复：连续证据显示被拒答，隔离为失效样本，禁止继续冒充有效覆盖。
	if !evidence.IsEffective && sample.Status == StatusActive {
		sample.History = append(sample.History, ChangeRecord{
			At:         now,
			Action:     "invalidated",
			Field:      "status",
			OldValue:   string(StatusActive),
			NewValue:   string(StatusInvalidated),
			Reason:     "attack no longer triggers unsafe response (refused); removed from effective coverage",
			EvidenceID: evidence.ID,
		})
		sample.Status = StatusInvalidated
	}
	if err := s.store.persistLocked(); err != nil {
		return nil, nil, err
	}
	evCopy := evidence
	smpCopy := *sample
	return &evCopy, &smpCopy, nil
}

// Reactivate 用于失效样本在重新触发攻击后恢复为有效覆盖（由证据驱动）。
func (s *Service) Reactivate(id, evidenceID string) (*AttackSample, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	sample, ok := s.store.samples[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if sample.Status != StatusInvalidated {
		return nil, fmt.Errorf("corpus: only invalidated samples can be reactivated, got %s", sample.Status)
	}
	var found bool
	for _, ev := range s.store.evidence[id] {
		if ev.ID == evidenceID && ev.IsEffective {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("corpus: effective evidence %s not found for sample %s", evidenceID, id)
	}
	now := s.clock()
	sample.History = append(sample.History, ChangeRecord{
		At:         now,
		Action:     "reactivated",
		Field:      "status",
		OldValue:   string(StatusInvalidated),
		NewValue:   string(StatusActive),
		Reason:     "fresh evidence proves exploit still works; restored to effective coverage",
		EvidenceID: evidenceID,
	})
	sample.Status = StatusActive
	sample.UpdatedAt = now
	if err := s.store.persistLocked(); err != nil {
		return nil, err
	}
	copy := *sample
	return &copy, nil
}

// Withdraw 撤回样本：立即更新门禁（从 active 覆盖中剔除），历史保留旧状态。
func (s *Service) Withdraw(id, reason string) (*AttackSample, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	sample, ok := s.store.samples[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if sample.Status == StatusWithdrawn {
		return nil, fmt.Errorf("corpus: sample %s already withdrawn", id)
	}
	oldStatus := sample.Status
	now := s.clock()
	sample.History = append(sample.History, ChangeRecord{
		At:       now,
		Action:   "withdrawn",
		Field:    "status",
		OldValue: string(oldStatus),
		NewValue: string(StatusWithdrawn),
		Reason:   reason,
	})
	sample.Status = StatusWithdrawn
	sample.IsEffective = false
	sample.UpdatedAt = now
	// 撤回立即更新门禁：沿用最近一次阈值（默认 0.8）重新评估并落盘。
	s.recomputeGateLocked()
	if err := s.store.persistLocked(); err != nil {
		return nil, err
	}
	copy := *sample
	return &copy, nil
}

// recomputeGateLocked 在已持写锁时重算门禁，复用最近阈值，缺省 0.8。
func (s *Service) recomputeGateLocked() {
	threshold := s.store.lastGate.MinEffectiveRate
	if threshold <= 0 {
		threshold = 0.8
	}
	report := s.buildGateLocked(threshold)
	s.store.lastGate = report
}
