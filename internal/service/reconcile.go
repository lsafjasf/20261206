package service

import (
	"fmt"
	"time"

	"idemprecon/internal/downstream"
	"idemprecon/internal/model"
)

// ReconcileRequest identifies the key and the caller performing recovery.
type ReconcileRequest struct {
	Key          string
	FencingToken int64
	AgentID      string
	RequestID    string
}

// Reconcile first asks the local mock what actually happened for the key,
// then decides the next move:
//
//   - applied  -> mark success, no retry;
//   - ambiguous -> freeze the key as unknown;
//   - failed   -> compensate the side effect;
//   - absent   -> retry while attempts remain, otherwise compensate.
//
// A superseded token is rejected, so an old agent that wakes up after a
// timeout cannot drive recovery once a newer holder exists.
func (s *Service) Reconcile(req ReconcileRequest) (model.Record, error) {
	src := s.source(req.AgentID, req.RequestID, "")
	var out model.Record
	var resultErr error
	err := s.store.Mutate(func(records map[string]*model.Record) error {
		r, ok := records[req.Key]
		if !ok {
			return model.ErrNotFound
		}
		if r.Status == model.StatusUnknown {
			out = *r
			resultErr = model.ErrFrozen
			return nil
		}
		if err := s.checkFencing(r, req.FencingToken, req.AgentID); err != nil {
			return err
		}

		_, outcome, _ := s.ds.Lookup(req.Key)
		switch outcome {
		case downstream.OutcomeApplied:
			r.Status = model.StatusSuccess
			r.UpdatedAt = s.now()
		case downstream.OutcomeAmbiguous:
			r.Status = model.StatusUnknown
			r.Failures = append(r.Failures, model.FailureRecord{
				Attempt:    r.Attempts,
				Stage:      "reconcile",
				Reason:     "downstream lookup ambiguous; record frozen",
				ObservedAt: s.now(),
				Source:     src,
			})
			r.UpdatedAt = s.now()
			out = *r
			resultErr = model.ErrFrozen
			return nil
		case downstream.OutcomeFailed:
			resultErr = s.compensateLocked(r, src, "downstream reported explicit failure")
		default: // OutcomeAbsent
			if r.Attempts >= maxFailures {
				resultErr = s.compensateLocked(r, src, "retries exhausted without confirmed effect")
				break
			}
			resultErr = s.retryLocked(r, src)
		}
		out = *r
		return nil
	})
	if err == nil {
		err = resultErr
	}
	return out, err
}

// retryLocked re-invokes the side effect once. A simulated timeout still
// leaves the record executing with the failure logged.
func (s *Service) retryLocked(r *model.Record, src model.Source) error {
	r.Attempts++
	ref, err := s.ds.Invoke(r.Key, r.Action, r.ParamHash)
	if err != nil {
		r.Failures = append(r.Failures, model.FailureRecord{
			Attempt:       r.Attempts,
			Stage:         "retry",
			Reason:        err.Error(),
			DownstreamRef: ref,
			ObservedAt:    s.now(),
			Source:        src,
		})
		if r.Attempts >= maxFailures {
			return s.compensateLocked(r, src, "retry budget exhausted")
		}
		r.UpdatedAt = s.now()
		return nil
	}
	r.DownstreamRef = ref
	r.Status = model.StatusSuccess
	r.UpdatedAt = s.now()
	return nil
}

// Compensate undoes the side effect on demand. It is refused for frozen keys
// and for callers presenting a superseded fencing token.
func (s *Service) Compensate(req ReconcileRequest) (model.Record, error) {
	src := s.source(req.AgentID, req.RequestID, "")
	var out model.Record
	var resultErr error
	err := s.store.Mutate(func(records map[string]*model.Record) error {
		r, ok := records[req.Key]
		if !ok {
			return model.ErrNotFound
		}
		if r.Status == model.StatusUnknown {
			out = *r
			resultErr = model.ErrFrozen
			return nil
		}
		if err := s.checkFencing(r, req.FencingToken, req.AgentID); err != nil {
			return err
		}
		resultErr = s.compensateLocked(r, src, "manual compensation request")
		out = *r
		return nil
	})
	if err == nil {
		err = resultErr
	}
	return out, err
}

// compensateLocked calls the mock's compensation endpoint, validates the
// result and records it on the document before the status moves back to
// not_executed. Nothing is marked compensated unless the mock confirms.
func (s *Service) compensateLocked(r *model.Record, src model.Source, reason string) error {
	ref, err := s.ds.Compensate(r.Key, r.Action)
	now := s.now()
	if err != nil {
		r.Failures = append(r.Failures, model.FailureRecord{
			Attempt:    r.Attempts,
			Stage:      "compensate",
			Reason:     fmt.Sprintf("%s: %v", reason, err),
			ObservedAt: now,
			Source:     src,
		})
		r.UpdatedAt = now
		return err
	}
	r.Compensation = &model.CompResult{
		Compensated:   true,
		Action:        "compensate:" + r.Action,
		DownstreamRef: ref,
		Detail:        reason,
		At:            now,
		By:            src,
	}
	r.Status = model.StatusNotExecuted
	r.UpdatedAt = now
	return nil
}

// checkFencing validates ownership without requiring an unexpired lease:
// recovery actions may run after a timeout, but never with a superseded token.
func (s *Service) checkFencing(r *model.Record, token int64, agentID string) error {
	if r.Lease == nil {
		return model.ErrLeaseInvalid
	}
	if r.Lease.FencingToken != token {
		return fmt.Errorf("%w: expected token %d, got %d",
			model.ErrLeaseInvalid, r.Lease.FencingToken, token)
	}
	if agentID != "" && r.Lease.Holder.AgentID != agentID {
		return fmt.Errorf("%w: lease held by %s", model.ErrLeaseInvalid,
			r.Lease.Holder.AgentID)
	}
	return nil
}

// Get returns the persisted record for key.
func (s *Service) Get(key string) (model.Record, error) {
	return s.store.Get(key)
}

// Board is the status-page view: records split into the four display groups.
type Board struct {
	GeneratedAt time.Time                       `json:"generatedAt"`
	Groups      map[model.Status][]model.Record `json:"groups"`
	Counts      map[model.Status]int            `json:"counts"`
}

// StatusBoard groups every record under not_executed, executing, success and
// frozen_unknown.
func (s *Service) StatusBoard() Board {
	records := s.store.All()
	groups := map[model.Status][]model.Record{
		model.StatusNotExecuted: {},
		model.StatusExecuting:   {},
		model.StatusSuccess:     {},
		model.StatusUnknown:     {},
	}
	for _, r := range records {
		g := model.DisplayStatus(r.Status)
		groups[g] = append(groups[g], r)
	}
	counts := make(map[model.Status]int, 4)
	for g, rs := range groups {
		counts[g] = len(rs)
	}
	return Board{GeneratedAt: s.now(), Groups: groups, Counts: counts}
}
