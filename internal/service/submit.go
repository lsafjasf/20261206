package service

import (
	"fmt"
	"time"

	"arbiter/internal/domain"
	"arbiter/internal/store"
)

// SubmittedItemInput 是一步提交里的单项判断。
type SubmittedItemInput struct {
	Key      domain.ChainKey `json:"key"`
	Citation domain.Citation `json:"citation"`
	Verdict  domain.Verdict  `json:"verdict"`
	Reason   string          `json:"reason"`
	Sources  []string        `json:"sources,omitempty"`
}

// AddStepRequest 向会话追加一步提交。
type AddStepRequest struct {
	SessionID string               `json:"sessionId"`
	Note      string               `json:"note,omitempty"`
	Items     []SubmittedItemInput `json:"items"`
}

// AddStep 把一步中的所有判断写入各自的仲裁链。
func (s *Service) AddStep(req AddStepRequest) (*domain.Session, *domain.SessionComparison, error) {
	if req.SessionID == "" {
		return nil, nil, fmt.Errorf("%w: sessionId is required", ErrInvalid)
	}
	if len(req.Items) == 0 {
		return nil, nil, fmt.Errorf("%w: step items are required", ErrInvalid)
	}
	for _, in := range req.Items {
		if err := validKey(in.Key); err != nil {
			return nil, nil, err
		}
		if err := validVerdict(in.Verdict); err != nil {
			return nil, nil, err
		}
	}

	var updated *domain.Session
	comparison := &domain.SessionComparison{}
	err := s.store.Update(func(tx *store.Tx) error {
		session := tx.Session(req.SessionID)
		if session == nil {
			return fmt.Errorf("%w: session %s", store.ErrNotFound, req.SessionID)
		}
		if session.Status != domain.SessionOpen {
			return fmt.Errorf("%w: session %s is %s", ErrInvalid, session.ID, session.Status)
		}

		now := time.Now().UTC()
		step := domain.Step{
			Index:       len(session.Steps),
			Note:        req.Note,
			SubmittedAt: now,
		}
		for _, in := range req.Items {
			item, reopened := applyJudgment(tx, in, session.AnnotatorID, now)
			step.Items = append(step.Items, domain.SubmittedItem{
				Key:              in.Key,
				Citation:         in.Citation,
				AnnotatorID:      session.AnnotatorID,
				Verdict:          in.Verdict,
				Reason:           in.Reason,
				Sources:          in.Sources,
				ProcessingStatus: latestStatus(item),
				SubmittedAt:      now,
			})
			if reopened {
				comparison.Conflicts = append(comparison.Conflicts, item.Key)
			}
		}
		session.Steps = append(session.Steps, step)
		session.UpdatedAt = now
		updated = clone(session)

		comparison.SessionID = session.ID
		for _, in := range req.Items {
			comparison.Items = append(comparison.Items, compareItem(tx.Item(in.Key)))
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return updated, comparison, nil
}

func applyJudgment(tx *store.Tx, in SubmittedItemInput, annotator string, now time.Time) (*domain.Item, bool) {
	item := tx.Item(in.Key)
	reopened := false
	if item == nil {
		item = &domain.Item{
			Key:       in.Key,
			Citation:  in.Citation,
			State:     domain.StateOpen,
			CreatedAt: now,
		}
	}
	if in.Citation.ID != "" {
		item.Citation = in.Citation
	}

	// 仲裁完成后才到达的证据：仅重开相关项，历史理由原样保留。
	if item.State == domain.StateDecided {
		old := clone(item)
		item.State = domain.StateReopened
		item.ProcessingStatus = domain.ProcQuarantined
		reopened = true
		judgment := newJudgment(tx, annotator, in, domain.ProcQuarantined, now)
		item.Judgments = append(item.Judgments, judgment)
		item.Events = append(item.Events, domain.ChainEvent{
			ID: tx.NewID("evt"), Kind: "reopened",
			Detail:     "late evidence quarantined; prior decision retained",
			OccurredAt: now,
		})
		item.UpdatedAt = now
		tx.PutItem(item)
		tx.Publish(domain.OutboxReopen, item.Key, old, map[string]interface{}{
			"judgmentId": judgment.ID,
			"state":      item.State,
		})
		return item, reopened
	}

	status := domain.ProcReceived
	if hasConflictAfter(item.Judgments, in.Verdict) {
		status = domain.ProcConflicted
		item.State = domain.StateConflicted
	}
	judgment := newJudgment(tx, annotator, in, status, now)
	item.Judgments = append(item.Judgments, judgment)
	item.ProcessingStatus = aggregateStatus(item)
	item.Events = append(item.Events, domain.ChainEvent{
		ID:         tx.NewID("evt"),
		Kind:       "judgment_added",
		Detail:     string(judgment.ProcessingStatus),
		OccurredAt: now,
	})
	item.UpdatedAt = now
	tx.PutItem(item)
	return item, reopened
}

func newJudgment(tx *store.Tx, annotator string, in SubmittedItemInput, status domain.ProcessingStatus, now time.Time) domain.Judgment {
	return domain.Judgment{
		ID:               tx.NewID("jud"),
		AnnotatorID:      annotator,
		Verdict:          in.Verdict,
		Reason:           in.Reason,
		Sources:          in.Sources,
		ProcessingStatus: status,
		ReceivedAt:       now,
	}
}

func hasConflictAfter(judgments []domain.Judgment, incoming domain.Verdict) bool {
	seenSupports, seenRefutes := incoming == domain.VerdictSupports, incoming == domain.VerdictRefutes
	for _, j := range judgments {
		switch j.Verdict {
		case domain.VerdictSupports:
			seenSupports = true
		case domain.VerdictRefutes:
			seenRefutes = true
		}
	}
	return seenSupports && seenRefutes
}

func aggregateStatus(item *domain.Item) domain.ProcessingStatus {
	quarantined, conflicted := 0, 0
	for _, j := range item.Judgments {
		if j.ProcessingStatus == domain.ProcQuarantined {
			quarantined++
		}
		if j.ProcessingStatus == domain.ProcConflicted {
			conflicted++
		}
	}
	if quarantined > 0 {
		return domain.ProcQuarantined
	}
	if conflicted > 0 {
		return domain.ProcConflicted
	}
	if len(item.Judgments) > 1 {
		return domain.ProcComparing
	}
	return domain.ProcReceived
}

func latestStatus(item *domain.Item) domain.ProcessingStatus {
	if len(item.Judgments) == 0 {
		return item.ProcessingStatus
	}
	return item.Judgments[len(item.Judgments)-1].ProcessingStatus
}
