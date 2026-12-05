package service

import (
	"fmt"
	"time"

	"pendingq/internal/model"
)

// EvidenceInput 新一轮外部证据。
type EvidenceInput struct {
	TaskID      string `json:"task_id"`
	EvidenceID  string `json:"evidence_id"`
	Key         string `json:"key"`
	TargetType  string `json:"target_type"`
	TargetValue string `json:"target_value"`
	Summary     string `json:"summary"`
	Version     int    `json:"version"`
}

func (s *Service) matchEvidence(q *model.Question, in EvidenceInput) bool {
	switch in.TargetType {
	case TargetQuestionKey:
		return q.Key == in.TargetValue
	case TargetTag:
		for _, tag := range q.Tags {
			if tag == in.TargetValue {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// ApplyEvidence 证据到达：只重开命中的已回答/已跳过问题；待答问题仅关联证据不重复创建。
func (s *Service) ApplyEvidence(in EvidenceInput) (*model.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.taskLocked(in.TaskID)
	if err != nil {
		return nil, err
	}
	if in.Version != task.Version {
		return nil, fmt.Errorf("%w: got v%d, task is at v%d", ErrVersionStale, in.Version, task.Version)
	}
	if in.EvidenceID == "" || in.Key == "" || in.TargetValue == "" {
		return nil, fmt.Errorf("%w: evidence id, key and target are required", ErrInvalidInput)
	}
	for _, e := range s.evidence {
		if e.ID == in.EvidenceID {
			return nil, fmt.Errorf("%w: evidence %s already exists", ErrInvalidInput, in.EvidenceID)
		}
	}

	now := s.stamp()
	ev := &model.Evidence{
		ID:          s.id("ev"),
		TaskID:      in.TaskID,
		Key:         in.Key,
		TargetType:  in.TargetType,
		TargetValue: in.TargetValue,
		Summary:     in.Summary,
		Matched:     []model.EvidenceImpact{},
		CreatedAt:   now,
	}

	reopenedAny := false
	for _, q := range s.taskQuestions(in.TaskID) {
		if !s.matchEvidence(q, in) {
			continue
		}
		q.EvidenceIDs = appendUnique(q.EvidenceIDs, ev.ID)
		before := string(q.Status)
		reopened := false
		if q.Status == model.StatusAnswered || q.Status == model.StatusSkipped {
			// 旧回答进入 History 保留；问题回到待答队列等待新一轮确认，不会自动改写答案。
			if q.Answer != nil {
				q.History = append(q.History, *q.Answer)
				q.Answer = nil
			}
			q.SkipReason = ""
			q.Status = model.StatusPending
			q.Reopened++
			q.Version = task.Version + 1
			q.Deadline = s.now().Add(time.Duration(task.TimeoutSeconds) * time.Second).UTC().Format(time.RFC3339Nano)
			q.UpdatedAt = now
			reopened = true
			reopenedAny = true
		}
		ev.Matched = append(ev.Matched, model.EvidenceImpact{
			QuestionID:  q.ID,
			QuestionKey: q.Key,
			Before:      before,
			After:       string(q.Status),
			Reopened:    reopened,
		})
	}

	if reopenedAny {
		task.Version++
	}
	ev.Version = task.Version
	task.UpdatedAt = now
	s.evidence[ev.ID] = ev
	if err := s.flush(); err != nil {
		return nil, err
	}
	return ev, nil
}

func appendUnique(items []string, v string) []string {
	for _, item := range items {
		if item == v {
			return items
		}
	}
	return append(items, v)
}
