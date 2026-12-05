package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	store *Store
	now   func() time.Time
}

func NewService(store *Store) *Service {
	return &Service{
		store: store,
		now:   time.Now,
	}
}

func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

func (s *Service) Submit(sub Submission) (SubmitResult, error) {
	var result SubmitResult
	err := s.store.WithTx(func(tx *Tx) error {
		current, err := tx.Checkpoint(sub.TaskID)
		if err != nil && !errors.Is(err, ErrCheckpointNotFound) {
			return err
		}

		now := s.now().UTC()
		assessment := Validate(sub, current, now)
		sortReasons(assessment.Compatibility)
		sortReasons(assessment.RejectionReasons)
		if !assessment.Compatible {
			result.Checkpoint = current
		}

		sequence := tx.NextSequence()
		item := Handoff{
			ID:               fmt.Sprintf("handoff-%d", sequence),
			TaskID:           sub.TaskID,
			SubagentID:       sub.SubagentID,
			Status:           StatusFallback,
			Compatible:       assessment.Compatible,
			Compatibility:    assessment.Compatibility,
			RejectionReasons: assessment.RejectionReasons,
			FallbackAgentID:  assessment.FallbackAgentID,
			FallbackReason:   assessment.FallbackReason,
			Tool:             sub.Tool,
			LeaseID:          sub.Lease.ID,
			CheckpointBefore: current.Version,
			CheckpointAfter:  current.Version,
			Parameters:       cloneRawMap(sub.Parameters),
			MappedParameters: cloneRawMap(assessment.MappedParameters),
			Candidate:        cloneJSON(sub.Candidate),
			Plan:             cloneJSON(sub.Plan),
			CreatedAt:        now,
		}

		if assessment.Compatible {
			next := Checkpoint{
				TaskID:     sub.TaskID,
				Version:    current.Version + 1,
				LeaseID:    sub.Lease.ID,
				SubagentID: sub.SubagentID,
				Candidate:  cloneJSON(sub.Candidate),
				Plan:       cloneJSON(sub.Plan),
				UpdatedAt:  now,
			}
			if err := tx.SetCheckpoint(next); err != nil {
				return err
			}
			item.Status = StatusAccepted
			item.CheckpointAfter = next.Version
			result.Checkpoint = next
		}

		tx.AppendHandoff(item)
		result.Handoff = item
		return nil
	})
	if err != nil {
		return SubmitResult{}, err
	}
	return result, nil
}

func (s *Service) CreateCheckpoint(taskID string, version uint64, candidate, plan json.RawMessage) (Checkpoint, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return Checkpoint{}, errors.New("task id is required")
	}
	if version == 0 {
		version = 1
	}
	now := s.now().UTC()
	cp := Checkpoint{
		TaskID:    taskID,
		Version:   version,
		Candidate: cloneJSON(candidate),
		Plan:      cloneJSON(plan),
		UpdatedAt: now,
	}
	err := s.store.WithTx(func(tx *Tx) error {
		return tx.SetCheckpoint(cp)
	})
	if err != nil {
		return Checkpoint{}, err
	}
	return cp, nil
}

func (s *Service) Checkpoint(taskID string) (Checkpoint, error) {
	return s.store.Checkpoint(taskID)
}

func (s *Service) Handoffs(taskID string, limit int) []Handoff {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.store.Handoffs(taskID, limit)
}
