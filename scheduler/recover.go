package scheduler

import (
	"time"

	"eventwake/domain"
)

// RecoverOutcome 汇总一次恢复重新校验的结果，作为运行证据。
type RecoverOutcome struct {
	Revalidated []domain.WakeRequest `json:"revalidated"`
	Rejected    []RejectedRequest    `json:"rejected"`
	At          time.Time            `json:"at"`
}

// RejectedRequest 描述恢复阶段被拒绝的旧请求及原因。
type RejectedRequest struct {
	Request domain.WakeRequest `json:"request"`
	Reason  string             `json:"reason"`
	Status  domain.Status      `json:"status"`
}

// Recover 从持久化存储加载旧的待唤醒请求并逐条重新校验。
// 规则：订阅已失效 -> stale；超过 TTL -> expired；与已处理记录冲突 -> duplicate；
// 其余请求保留来源、版本并以 queued 状态重新入队。
func (s *Scheduler) Recover(reg Registry) (RecoverOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := RecoverOutcome{At: s.now(), Revalidated: []domain.WakeRequest{}, Rejected: []RejectedRequest{}}
	if s.st == nil {
		return out, nil
	}

	pending, err := s.st.LoadPending()
	if err != nil {
		return out, err
	}
	processed, err := s.st.LoadProcessed()
	if err != nil {
		return out, err
	}

	// 重建已处理去重集合。
	// 恢复以磁盘为准：先清空内存中的队列与去重集合，再由持久化记录重建。
	s.queue = s.queue[:0]
	clear(s.seen)
	for _, r := range processed {
		s.seen[r.DedupKey] = struct{}{}
	}

	now := s.now()
	for _, req := range pending {
		key := req.DedupKey()
		reject := func(status domain.Status, reason string) {
			req.Status = status
			out.Rejected = append(out.Rejected, RejectedRequest{Request: req, Reason: reason, Status: status})
			s.recordDeadLetter(req, reason, now)
			s.evidenceForRequest(req, PhaseRejected, status, reason, 0, len(s.queue), now, false, now.Sub(req.EnqueuedAt), 0)
		}

		if _, ok := s.seen[key]; ok {
			reject(domain.StatusDuplicate, "already processed before crash")
			continue
		}
		if now.After(req.ExpiresAt) {
			reject(domain.StatusExpired, "expired while offline")
			continue
		}
		if reg != nil && !reg.IsSubscribed(req.TenantID, req.AgentID) {
			reject(domain.StatusStale, "subscription no longer valid")
			continue
		}

		// 重新校验通过：保留原始来源、版本与排队时间，状态恢复为 queued。
		req.Status = domain.StatusQueued
		s.seq++
		s.queue = append(s.queue, queued{req: req, seq: s.seq})
		s.seen[key] = struct{}{}
		out.Revalidated = append(out.Revalidated, req)
	}

	s.persistPendingLocked()
	return out, nil
}
