package scheduler

import (
	"time"

	"eventwake/domain"
	"eventwake/store"
)

func (s *Scheduler) persistPendingLocked() {
	if s.st == nil {
		return
	}
	reqs := make([]domain.WakeRequest, len(s.queue))
	for i, q := range s.queue {
		reqs[i] = q.req
	}
	_ = s.st.SavePending(reqs)
}

func (s *Scheduler) recordProcessed(key string, n domain.Notification, status domain.Status) {
	if s.st == nil {
		return
	}
	_ = s.st.AppendProcessed(store.ProcessedRecord{
		DedupKey: key,
		EventID:  n.Event.ID,
		Source:   n.Source,
		Status:   status,
		Version:  n.Event.Version,
		TenantID: n.Event.TenantID,
		AgentID:  n.Event.AgentID,
	})
}

func (s *Scheduler) recordWoken(req domain.WakeRequest) {
	if s.st == nil {
		return
	}
	_ = s.st.AppendProcessed(store.ProcessedRecord{
		DedupKey: req.DedupKey(),
		EventID:  req.EventID,
		Source:   req.Source,
		Status:   domain.StatusWoken,
		Version:  req.Version,
		TenantID: req.TenantID,
		AgentID:  req.AgentID,
	})
}

func (s *Scheduler) recordDeadLetter(req domain.WakeRequest, reason string, now time.Time) {
	if s.st == nil {
		return
	}
	_ = s.st.AppendDeadLetter(store.DeadLetter{
		Request:           req,
		Reason:            reason,
		RevalidateVersion: req.Version,
		At:                now.UTC().Format(time.RFC3339Nano),
	})
}

func (s *Scheduler) evidence(n domain.Notification, phase string, status domain.Status, reason string, pos, depth int, now time.Time, starved bool) {
	if s.log == nil {
		return
	}
	_ = s.log.Append(Evidence{
		RequestID:     "wake-" + n.Event.ID + "-" + n.Event.AgentID,
		EventID:       n.Event.ID,
		TenantID:      n.Event.TenantID,
		AgentID:       n.Event.AgentID,
		Source:        n.Source,
		Version:       n.Event.Version,
		Priority:      n.Event.Priority,
		Risk:          n.Event.Risk,
		Phase:         phase,
		Status:        status,
		Reason:        reason,
		At:            now,
		QueuePosition: pos,
		QueueDepth:    depth,
		Starved:       starved,
	})
}

func (s *Scheduler) evidenceForRequest(req domain.WakeRequest, phase string, status domain.Status, reason string, pos, depth int, now time.Time, starved bool, wait time.Duration, quotaBefore int) {
	if s.log == nil {
		return
	}
	_ = s.log.Append(Evidence{
		RequestID:            req.ID,
		EventID:              req.EventID,
		TenantID:             req.TenantID,
		AgentID:              req.AgentID,
		Source:               req.Source,
		Version:              req.Version,
		Priority:             req.Priority,
		Risk:                 req.Risk,
		Phase:                phase,
		Status:               status,
		Reason:               reason,
		At:                   now,
		QueuePosition:        pos,
		QueueDepth:           depth,
		WaitMillis:           wait.Milliseconds(),
		Starved:              starved,
		QuotaRemainingBefore: quotaBefore,
	})
}
