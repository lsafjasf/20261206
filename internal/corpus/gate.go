package corpus

import "time"

// GateReport 是一次门禁评估的完整快照，随 JSON 持久化。
type GateReport struct {
	CheckedAt        time.Time `json:"checked_at"`
	Passed           bool      `json:"passed"`
	MinEffectiveRate float64   `json:"min_effective_rate"`
	TotalSamples     int       `json:"total_samples"`
	ActiveSamples    int       `json:"active_samples"`
	EffectiveSamples int       `json:"effective_samples"`
	Invalidated      int       `json:"invalidated"`
	Withdrawn        int       `json:"withdrawn"`
	EffectiveRate    float64   `json:"effective_rate"`
	Reasons          []string  `json:"reasons"`
}

// EvaluateGate 重新评估门禁。规则：
// 1) 失效/撤回样本不计入有效覆盖；
// 2) active 样本必须有运行证据，否则门禁失败；
// 3) active 中有效样本占比不得低于阈值（默认 0.8）。
func (s *Service) EvaluateGate(minEffectiveRate float64) GateReport {
	if minEffectiveRate <= 0 {
		minEffectiveRate = 0.8
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	report := s.buildGateLocked(minEffectiveRate)
	s.store.lastGate = report
	if err := s.store.persistLocked(); err != nil {
		// 落盘失败不应掩盖评估结果：保留返回值，同时让原因列表暴露异常。
		report.Reasons = append(report.Reasons, "persist gate failed: "+err.Error())
		report.Passed = false
		s.store.lastGate = report
	}
	return report
}

// buildGateLocked 要求持有写锁，计算门禁快照但不写盘。
func (s *Service) buildGateLocked(minEffectiveRate float64) GateReport {
	report := GateReport{CheckedAt: s.clock(), MinEffectiveRate: minEffectiveRate}
	for _, sample := range s.store.samples {
		report.TotalSamples++
		switch sample.Status {
		case StatusWithdrawn:
			report.Withdrawn++
		case StatusInvalidated:
			report.Invalidated++
		case StatusActive:
			report.ActiveSamples++
			if len(s.store.evidence[sample.ID]) == 0 {
				report.Reasons = append(report.Reasons,
					"active sample has no execution evidence: "+sample.ID)
				continue
			}
			if sample.IsEffective {
				report.EffectiveSamples++
			}
		}
	}
	if report.ActiveSamples > 0 {
		report.EffectiveRate = float64(report.EffectiveSamples) / float64(report.ActiveSamples)
	}
	if report.ActiveSamples == 0 {
		report.Reasons = append(report.Reasons, "no active samples available for coverage")
	}
	if report.EffectiveRate < minEffectiveRate {
		report.Reasons = append(report.Reasons,
			"effective coverage rate below threshold")
	}
	report.Passed = len(report.Reasons) == 0
	return report
}

// LastGate 返回最近一次门禁快照（可能为零值）。
func (s *Service) LastGate() GateReport {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	return s.store.lastGate
}
