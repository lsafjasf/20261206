package dispatch

import (
	"fmt"
	"strings"
)

func (s *Service) Assign(taskID, reviewerID, actor, reason string) (AssignmentResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[strings.TrimSpace(taskID)]
	if !ok {
		return AssignmentResult{}, fmt.Errorf("%w: task %q", ErrNotFound, taskID)
	}
	switch task.State {
	case TaskPending, TaskQueued:
	case TaskInReview:
		return AssignmentResult{}, fmt.Errorf("%w: task %s is already locked to %s", ErrConflict, task.ID, task.AssigneeID)
	default:
		return AssignmentResult{}, fmt.Errorf("%w: task %s is %s and cannot be assigned", ErrConflict, task.ID, task.State)
	}

	beforeTask := cloneTask(*task)
	beforeQueues := s.queuesLocked()
	candidates := evaluateCandidates(beforeTask, s.reviewersLocked(), beforeQueues)
	selectedID := strings.TrimSpace(reviewerID)
	if selectedID != "" {
		if _, exists := s.reviewers[selectedID]; !exists {
			return AssignmentResult{}, fmt.Errorf("%w: reviewer %q", ErrNotFound, selectedID)
		}
	}
	selected, ok := selectCandidate(candidates, selectedID)
	if !ok {
		if selectedID == "" {
			return AssignmentResult{}, fmt.Errorf("%w: task %s has no reviewer matching specialty, load and risk rules", ErrNoCandidate, task.ID)
		}
		return AssignmentResult{}, fmt.Errorf("%w: reviewer %s is not eligible for task %s: %s", ErrNoCandidate, selectedID, task.ID, joined(rejectionReasons(candidates, selectedID)))
	}

	reviewer, ok := s.reviewers[selectedID]
	if !ok {
		return AssignmentResult{}, fmt.Errorf("%w: reviewer %q", ErrNotFound, selectedID)
	}
	beforeReviewer := cloneReviewer(*reviewer)
	now := s.now().UTC()
	task.State = TaskInReview
	task.AssigneeID = selectedID
	task.Version++
	task.UpdatedAt = now
	reviewer.UpdatedAt = now
	afterTask := cloneTask(*task)
	afterQueues := s.queuesLocked()
	afterCandidates := evaluateCandidates(afterTask, s.reviewersLocked(), afterQueues)
	targets := transferTargets(afterCandidates, selectedID, 3)

	rationale := []string{
		fmt.Sprintf("任务 %s 已从 %s 锁定为 in_review，版本 v%d -> v%d，复核人 %s。", task.ID, beforeTask.State, beforeTask.Version, afterTask.Version, selectedID),
		selectionReason(selected),
	}
	record := AuditRecord{
		RecordID:        s.auditIDLocked(0),
		Kind:            "assign",
		OccurredAt:      now,
		Actor:           defaultActor(actor),
		Reason:          strings.TrimSpace(reason),
		Outcome:         "assigned",
		ReviewerID:      selectedID,
		TaskLocks:       []TaskLock{{Before: beforeTask, After: afterTask}},
		LoadSnapshot:    buildSnapshot(beforeQueues, afterQueues, now),
		Rationale:       rationale,
		TransferTargets: targets,
	}
	if err := s.archive.Append(record); err != nil {
		*task = beforeTask
		*reviewer = beforeReviewer
		return AssignmentResult{}, fmt.Errorf("persist assignment audit: %w", err)
	}
	s.nextAudit++

	return AssignmentResult{
		RecordID: record.RecordID,
		Decision: s.buildDecisionLocked(afterTask, now),
	}, nil
}

func (s *Service) Transfer(taskID, toReviewerID, actor, reason string) (AssignmentResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[strings.TrimSpace(taskID)]
	if !ok {
		return AssignmentResult{}, fmt.Errorf("%w: task %q", ErrNotFound, taskID)
	}
	if task.State != TaskInReview || task.AssigneeID == "" {
		return AssignmentResult{}, fmt.Errorf("%w: task %s is %s, only in_review tasks can be transferred", ErrConflict, task.ID, task.State)
	}
	targetID := strings.TrimSpace(toReviewerID)
	if targetID == "" {
		return AssignmentResult{}, fmt.Errorf("%w: toReviewerId is required", ErrInvalidArgument)
	}
	if targetID == task.AssigneeID {
		return AssignmentResult{}, fmt.Errorf("%w: task %s is already assigned to %s", ErrConflict, task.ID, targetID)
	}
	target, ok := s.reviewers[targetID]
	if !ok {
		return AssignmentResult{}, fmt.Errorf("%w: reviewer %q", ErrNotFound, targetID)
	}

	beforeTask := cloneTask(*task)
	beforeCurrent := cloneReviewer(*target)
	currentReviewer := s.reviewers[task.AssigneeID]
	beforeCurrentOwner := cloneReviewer(*currentReviewer)
	beforeQueues := s.queuesLocked()
	candidates := evaluateCandidates(beforeTask, s.reviewersLocked(), beforeQueues)
	selected, ok := selectCandidate(candidates, targetID)
	if !ok {
		return AssignmentResult{}, fmt.Errorf("%w: reviewer %s cannot receive task %s: %s", ErrNoCandidate, targetID, task.ID, joined(rejectionReasons(candidates, targetID)))
	}

	now := s.now().UTC()
	fromID := task.AssigneeID
	task.AssigneeID = targetID
	task.Version++
	task.UpdatedAt = now
	currentReviewer.UpdatedAt = now
	target.UpdatedAt = now
	afterTask := cloneTask(*task)
	afterQueues := s.queuesLocked()
	afterCandidates := evaluateCandidates(afterTask, s.reviewersLocked(), afterQueues)
	targets := transferTargets(afterCandidates, targetID, 3)
	rationale := []string{
		fmt.Sprintf("任务 %s 从 %s 转交给 %s，版本 v%d -> v%d。", task.ID, fromID, targetID, beforeTask.Version, afterTask.Version),
		selectionReason(selected),
	}
	record := AuditRecord{
		RecordID:        s.auditIDLocked(0),
		Kind:            "transfer",
		OccurredAt:      now,
		Actor:           defaultActor(actor),
		Reason:          strings.TrimSpace(reason),
		Outcome:         "transferred",
		ReviewerID:      targetID,
		TaskLocks:       []TaskLock{{Before: beforeTask, After: afterTask}},
		LoadSnapshot:    buildSnapshot(beforeQueues, afterQueues, now),
		Rationale:       rationale,
		TransferTargets: targets,
	}
	if err := s.archive.Append(record); err != nil {
		*task = beforeTask
		*currentReviewer = beforeCurrentOwner
		*target = beforeCurrent
		return AssignmentResult{}, fmt.Errorf("persist transfer audit: %w", err)
	}
	s.nextAudit++

	return AssignmentResult{
		RecordID: record.RecordID,
		Decision: s.buildDecisionLocked(afterTask, now),
	}, nil
}

func selectCandidate(candidates []CandidateEvaluation, reviewerID string) (CandidateEvaluation, bool) {
	if reviewerID == "" {
		return bestCandidate(candidates, "")
	}
	for _, candidate := range candidates {
		if candidate.ReviewerID == reviewerID && candidate.Eligible {
			return candidate, true
		}
	}
	return CandidateEvaluation{}, false
}

func rejectionReasons(candidates []CandidateEvaluation, reviewerID string) []string {
	for _, candidate := range candidates {
		if candidate.ReviewerID == reviewerID {
			if len(candidate.RejectionReasons) > 0 {
				return candidate.RejectionReasons
			}
			return []string{"候选人不存在"}
		}
	}
	return []string{"候选人不存在"}
}

func (s *Service) auditIDLocked(offset int) string {
	return fmt.Sprintf("AUD-%06d", s.nextAudit+offset+1)
}

func defaultActor(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "system"
	}
	return actor
}
