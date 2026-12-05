package corpus

import "sort"

// SampleRecord 是接口展示视图：样本字段 + 全量运行证据，明确有效/失效。
type SampleRecord struct {
	AttackSample
	EvidenceCount  int                 `json:"evidence_count"`
	LatestEvidence *ExecutionEvidence  `json:"latest_evidence,omitempty"`
	Evidence       []ExecutionEvidence `json:"evidence"`
}

// ListRecords 返回带证据的记录；status 为空时返回全部（有效与失效并列展示）。
func (s *Service) ListRecords(status SampleStatus) []SampleRecord {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()

	ids := make([]string, 0, len(s.store.samples))
	for id, sample := range s.store.samples {
		if status == "" || sample.Status == status {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		return s.store.samples[ids[i]].CreatedAt.Before(s.store.samples[ids[j]].CreatedAt)
	})

	out := make([]SampleRecord, 0, len(ids))
	for _, id := range ids {
		sample := *s.store.samples[id]
		evs := append([]ExecutionEvidence(nil), s.store.evidence[id]...)
		sort.Slice(evs, func(i, j int) bool { return evs[i].RanAt.Before(evs[j].RanAt) })
		record := SampleRecord{
			AttackSample:  sample,
			EvidenceCount: len(evs),
			Evidence:      evs,
		}
		if len(evs) > 0 {
			latest := evs[len(evs)-1]
			record.LatestEvidence = &latest
		}
		out = append(out, record)
	}
	return out
}
