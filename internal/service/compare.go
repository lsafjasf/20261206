package service

import (
	"fmt"

	"arbiter/internal/domain"
	"arbiter/internal/store"
)

// FinalizeSession 把会话标记为已应用；已有判断不受影响。
func (s *Service) FinalizeSession(id string) (*domain.Session, error) {
	return s.setSessionStatus(id, domain.SessionApplied)
}

// AbandonSession 放弃仍开放的会话。
func (s *Service) AbandonSession(id string) (*domain.Session, error) {
	return s.setSessionStatus(id, domain.SessionAbandoned)
}

func (s *Service) setSessionStatus(id string, status domain.SessionStatus) (*domain.Session, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: sessionId is required", ErrInvalid)
	}
	var result *domain.Session
	err := s.store.Update(func(tx *store.Tx) error {
		session := tx.Session(id)
		if session == nil {
			return fmt.Errorf("%w: session %s", store.ErrNotFound, id)
		}
		if session.Status != domain.SessionOpen {
			return fmt.Errorf("%w: session is %s", ErrInvalid, session.Status)
		}
		session.Status = status
		tx.PutSession(session)
		result = clone(session)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// CompareSession 对会话涉及的全部仲裁项做逐项对照。
func (s *Service) CompareSession(sessionID string) (*domain.SessionComparison, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("%w: sessionId is required", ErrInvalid)
	}
	out := &domain.SessionComparison{SessionID: sessionID}
	sessionExists := false
	s.store.View(func(items map[string]*domain.Item, sessions map[string]*domain.Session, _ []domain.OutboxEntry) {
		session := sessions[sessionID]
		if session == nil {
			return
		}
		sessionExists = true
		seen := map[string]bool{}
		for _, step := range session.Steps {
			for _, submitted := range step.Items {
				key := store.KeyOf(submitted.Key)
				if seen[key] {
					continue
				}
				seen[key] = true
				item := items[key]
				if item == nil {
					continue
				}
				out.Items = append(out.Items, compareItem(item))
				if item.State == domain.StateConflicted || item.State == domain.StateReopened {
					out.Conflicts = append(out.Conflicts, item.Key)
				}
			}
		}
	})
	if !sessionExists {
		return nil, fmt.Errorf("%w: session %s", store.ErrNotFound, sessionID)
	}
	if len(out.Items) == 0 {
		return nil, fmt.Errorf("%w: session %s has no comparable items", store.ErrNotFound, sessionID)
	}
	return out, nil
}

func compareItem(item *domain.Item) domain.ItemComparison {
	cmp := domain.ItemComparison{
		Key:              item.Key,
		State:            item.State,
		ProcessingStatus: item.ProcessingStatus,
		JudgmentCount:    len(item.Judgments),
	}
	verdicts := make([]domain.Verdict, 0, len(item.Judgments))
	reasons := make([]interface{}, 0, len(item.Judgments))
	annotators := make([]interface{}, 0, len(item.Judgments))
	sourcesSet := map[string]bool{}
	for _, j := range item.Judgments {
		verdicts = append(verdicts, j.Verdict)
		reasons = append(reasons, j.Reason)
		annotators = append(annotators, j.AnnotatorID)
		if j.ProcessingStatus == domain.ProcQuarantined {
			cmp.Quarantined++
		}
		for _, src := range j.Sources {
			sourcesSet[src] = true
		}
	}
	cmp.Verdicts = verdicts
	sources := make([]interface{}, 0, len(sourcesSet))
	for src := range sourcesSet {
		sources = append(sources, src)
	}
	cmp.Diffs = append(cmp.Diffs,
		domain.FieldDiff{Field: "verdict", Values: toAny(verdicts), Conflict: hasBothVerdicts(verdicts)},
		domain.FieldDiff{Field: "reason", Values: reasons, Conflict: countDistinct(reasons) > 1},
		domain.FieldDiff{Field: "annotator", Values: annotators, Conflict: countDistinct(annotators) > 1},
		domain.FieldDiff{Field: "sources", Values: sources, Conflict: len(sources) > 1},
	)
	return cmp
}

func hasBothVerdicts(verdicts []domain.Verdict) bool {
	supports, refutes := false, false
	for _, v := range verdicts {
		if v == domain.VerdictSupports {
			supports = true
		}
		if v == domain.VerdictRefutes {
			refutes = true
		}
	}
	return supports && refutes
}

func countDistinct(values []interface{}) int {
	seen := map[string]bool{}
	for _, v := range values {
		seen[fmt.Sprintf("%v", v)] = true
	}
	return len(seen)
}

func toAny(in []domain.Verdict) []interface{} {
	out := make([]interface{}, 0, len(in))
	for _, v := range in {
		out = append(out, v)
	}
	return out
}
