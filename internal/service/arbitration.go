package service

import (
	"fmt"
	"time"

	"arbiter/internal/domain"
	"arbiter/internal/store"
)

// DecideRequest 给出仲裁最终决定。
type DecideRequest struct {
	Key       domain.ChainKey `json:"key"`
	ArbiterID string          `json:"arbiterId"`
	Outcome   domain.Verdict  `json:"outcome"`
	Reason    string          `json:"reason"`
}

// Decide 对一个仲裁项下最终决定；重开后的再决定会保留旧决定。
func (s *Service) Decide(req DecideRequest) (*domain.Item, error) {
	if err := validKey(req.Key); err != nil {
		return nil, err
	}
	if req.ArbiterID == "" {
		return nil, fmt.Errorf("%w: arbiterId is required", ErrInvalid)
	}
	if err := validVerdict(req.Outcome); err != nil {
		return nil, err
	}
	if req.Reason == "" {
		return nil, fmt.Errorf("%w: reason is required", ErrInvalid)
	}

	var result *domain.Item
	err := s.store.Update(func(tx *store.Tx) error {
		item := tx.Item(req.Key)
		if item == nil {
			return fmt.Errorf("%w: item %s", store.ErrNotFound, store.KeyOf(req.Key))
		}
		old := clone(item)
		now := time.Now().UTC()

		// 回退点保留旧值，决定本身可据此撤销。
		rb := domain.RollbackPoint{
			ID:           tx.NewID("rb"),
			Reason:       "snapshot before decision " + string(req.Outcome),
			CreatedAt:    now,
			PrevState:    item.State,
			PrevDecision: clone(item.Decision),
			Snapshot:     *clone(item),
		}
		item.RollbackPoints = append(item.RollbackPoints, rb)

		decision := domain.Decision{
			ID:        tx.NewID("dec"),
			Outcome:   req.Outcome,
			Reason:    req.Reason,
			ArbiterID: req.ArbiterID,
			DecidedAt: now,
		}
		if item.Decision != nil {
			decision.ReplacedID = item.Decision.ID
			item.DecisionHistory = append(item.DecisionHistory, *item.Decision)
		}
		item.Decision = &decision
		item.State = domain.StateDecided
		item.ProcessingStatus = statusForOutcome(req.Outcome)
		item.Events = append(item.Events, domain.ChainEvent{
			ID: tx.NewID("evt"), Kind: "decided",
			Detail:     decision.ID,
			OccurredAt: now,
		})
		item.UpdatedAt = now
		tx.PutItem(item)
		tx.Publish(domain.OutboxDecision, item.Key, old, decision)
		result = clone(item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func statusForOutcome(v domain.Verdict) domain.ProcessingStatus {
	switch v {
	case domain.VerdictSupports:
		return domain.ProcAccepted
	case domain.VerdictRefutes:
		return domain.ProcRejected
	default:
		return domain.ProcQuarantined
	}
}

// DissentRequest 提交对最终决定的异议。
type DissentRequest struct {
	Key         domain.ChainKey `json:"key"`
	AnnotatorID string          `json:"annotatorId"`
	Verdict     domain.Verdict  `json:"verdict"`
	Reason      string          `json:"reason"`
}

// Dissent 追加异议，绝不改写已有决定或判断。
func (s *Service) Dissent(req DissentRequest) (*domain.Item, error) {
	if err := validKey(req.Key); err != nil {
		return nil, err
	}
	if req.AnnotatorID == "" || req.Reason == "" {
		return nil, fmt.Errorf("%w: annotatorId and reason are required", ErrInvalid)
	}
	if err := validVerdict(req.Verdict); err != nil {
		return nil, err
	}

	var result *domain.Item
	err := s.store.Update(func(tx *store.Tx) error {
		item := tx.Item(req.Key)
		if item == nil {
			return fmt.Errorf("%w: item %s", store.ErrNotFound, store.KeyOf(req.Key))
		}
		if item.Decision == nil {
			return fmt.Errorf("%w: item has no decision to dissent from", ErrInvalid)
		}
		old := clone(item)
		now := time.Now().UTC()
		dissent := domain.Dissent{
			ID:          tx.NewID("dis"),
			AnnotatorID: req.AnnotatorID,
			Verdict:     req.Verdict,
			Reason:      req.Reason,
			CreatedAt:   now,
		}
		item.Dissents = append(item.Dissents, dissent)
		item.Events = append(item.Events, domain.ChainEvent{
			ID: tx.NewID("evt"), Kind: "dissent_added",
			Detail:     dissent.ID,
			OccurredAt: now,
		})
		item.UpdatedAt = now
		tx.PutItem(item)
		tx.Publish(domain.OutboxDissent, item.Key, old, dissent)
		result = clone(item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// RollbackRequest 按回退点撤销决定并恢复旧值。
type RollbackRequest struct {
	Key             domain.ChainKey `json:"key"`
	RollbackPointID string          `json:"rollbackPointId"`
	Reason          string          `json:"reason"`
}

// Rollback 把仲裁项恢复到回退点快照，保留全部历史链。
func (s *Service) Rollback(req RollbackRequest) (*domain.Item, error) {
	if err := validKey(req.Key); err != nil {
		return nil, err
	}
	if req.RollbackPointID == "" {
		return nil, fmt.Errorf("%w: rollbackPointId is required", ErrInvalid)
	}
	var result *domain.Item
	err := s.store.Update(func(tx *store.Tx) error {
		item := tx.Item(req.Key)
		if item == nil {
			return fmt.Errorf("%w: item %s", store.ErrNotFound, store.KeyOf(req.Key))
		}
		old := clone(item)
		var target *domain.RollbackPoint
		for i := range item.RollbackPoints {
			if item.RollbackPoints[i].ID == req.RollbackPointID {
				target = &item.RollbackPoints[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("%w: rollback point %s", store.ErrNotFound, req.RollbackPointID)
		}
		if target.AppliedAt != nil {
			return fmt.Errorf("%w: rollback point already applied", ErrInvalid)
		}
		now := time.Now().UTC()
		restored := *clone(item)
		// 只恢复回退点保存的旧值；判断、异议与事件链继续累积、不被覆盖。
		restored.State = target.PrevState
		restored.Decision = target.PrevDecision
		restored.ProcessingStatus = target.Snapshot.ProcessingStatus
		for i := range restored.RollbackPoints {
			if restored.RollbackPoints[i].ID == target.ID {
				appliedAt := now
				restored.RollbackPoints[i].AppliedAt = &appliedAt
			}
		}
		for i := range restored.RollbackPoints {
			if restored.RollbackPoints[i].ID == target.ID {
				appliedAt := now
				restored.RollbackPoints[i].AppliedAt = &appliedAt
			}
		}
		restored.Events = append(restored.Events, domain.ChainEvent{
			ID: tx.NewID("evt"), Kind: "rolled_back",
			Detail:     target.ID + " " + req.Reason,
			OccurredAt: now,
		})
		restored.UpdatedAt = now
		tx.PutItem(&restored)
		tx.Publish(domain.OutboxRollback, restored.Key, old, map[string]interface{}{
			"rollbackPointId": target.ID,
			"restoredState":   restored.State,
		})
		result = clone(&restored)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
