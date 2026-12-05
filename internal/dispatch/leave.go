package dispatch

import (
	"fmt"
	"sort"
	"strings"
)

func (s *Service) Leave(reviewerID, actor, reason string) (LeaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := strings.TrimSpace(reviewerID)
	reviewer, ok := s.reviewers[id]
	if !ok {
		return LeaveResult{}, fmt.Errorf("%w: reviewer %q", ErrNotFound, reviewerID)
	}
	if reviewer.State != ReviewerActive {
		return LeaveResult{}, fmt.Errorf("%w: reviewer %s is already %s", ErrConflict, id, reviewer.State)
	}

	savedTasks := cloneTasks(s.tasks)
	savedReviewers := cloneReviewers(s.reviewers)
	savedWorkloads := cloneWorkloads(s.workloads)
	now := s.now().UTC()
	beforeQueues := s.queuesLocked()

	reviewer.State = ReviewerOnLeave
	reviewer.UpdatedAt = now
	if record, exists := s.workloads[id]; exists {
		record.ProcessingStatus = "reprocessed"
		record.State = string(ReviewerOnLeave)
	}

	affected := make([]Task, 0)
	for _, task := range s.tasksLocked() {
		if task.State == TaskInReview && task.AssigneeID == id {
			affected = append(affected, task)
		}
	}
	sort.Slice(affected, func(i, j int) bool {
		if affected[i].CreatedAt.Equal(affected[j].CreatedAt) {
			return affected[i].ID < affected[j].ID
		}
		return affected[i].CreatedAt.Before(affected[j].CreatedAt)
	})

	result := LeaveResult{ReviewerID: id, State: ReviewerOnLeave, Impacted: make([]LeaveImpact, 0), RecordIDs: make([]string, 0)}
	records := make([]AuditRecord, 0, max(1, len(affected)))
	for _, snapshot := range affected {
		task := s.tasks[snapshot.ID]
		beforeTask := cloneTask(*task)
		queuesBefore := beforeQueues
		if len(records) > 0 {
			queuesBefore = s.queuesLocked()
		}
		task.State = TaskQueued
		task.AssigneeID = ""
		task.Version++
		task.UpdatedAt = now

		queuedTask := cloneTask(*task)
		candidates := evaluateCandidates(queuedTask, s.reviewersLocked(), s.queuesLocked())
		impact := LeaveImpact{TaskID: task.ID, Title: task.Title}
		rationale := []string{
			fmt.Sprintf("人员 %s 离岗，任务 %s 从 %s 释放并自动重排。", id, task.ID, beforeTask.AssigneeID),
		}
		outcome := "queued"
		var targets []TransferTarget
		if best, found := bestCandidate(candidates, ""); found {
			targetReviewer := s.reviewers[best.ReviewerID]
			task.State = TaskInReview
			task.AssigneeID = best.ReviewerID
			task.Version++
			task.UpdatedAt = now
			targetReviewer.UpdatedAt = now
			outcome = "reassigned"
			impact.AssigneeID = best.ReviewerID
			result.Reassigned++
			rationale = append(rationale, selectionReason(best))
			afterCandidates := evaluateCandidates(cloneTask(*task), s.reviewersLocked(), s.queuesLocked())
			targets = transferTargets(afterCandidates, best.ReviewerID, 3)
		} else {
			result.Queued++
			rationale = append(rationale, "重排时没有满足专长、负载与风险条件的候选人，任务进入 queued。")
		}
		impact.Outcome = outcome
		result.Impacted = append(result.Impacted, impact)

		afterTask := cloneTask(*task)
		record := AuditRecord{
			RecordID:        s.auditIDLocked(len(records)),
			Kind:            "leave_reroute",
			OccurredAt:      now,
			Actor:           defaultActor(actor),
			Reason:          strings.TrimSpace(reason),
			Outcome:         outcome,
			ReviewerID:      id,
			TaskLocks:       []TaskLock{{Before: beforeTask, After: afterTask}},
			LoadSnapshot:    buildSnapshot(queuesBefore, s.queuesLocked(), now),
			Rationale:       rationale,
			TransferTargets: append([]TransferTarget(nil), targets...),
		}
		records = append(records, record)
		impact.RecordID = record.RecordID
		result.Impacted[len(result.Impacted)-1] = impact
		result.RecordIDs = append(result.RecordIDs, record.RecordID)
	}
	if len(records) == 0 {
		record := AuditRecord{
			RecordID:     s.auditIDLocked(0),
			Kind:         "reviewer_leave",
			OccurredAt:   now,
			Actor:        defaultActor(actor),
			Reason:       strings.TrimSpace(reason),
			Outcome:      "on_leave",
			ReviewerID:   id,
			TaskLocks:    []TaskLock{},
			LoadSnapshot: buildSnapshot(beforeQueues, s.queuesLocked(), now),
			Rationale:    []string{fmt.Sprintf("人员 %s 已离岗，没有未完成的已锁定任务。", id)},
		}
		records = append(records, record)
		result.RecordIDs = append(result.RecordIDs, record.RecordID)
	}
	if err := s.archive.AppendBatch(records); err != nil {
		s.tasks = savedTasks
		s.reviewers = savedReviewers
		s.workloads = savedWorkloads
		return LeaveResult{}, fmt.Errorf("persist leave audit: %w", err)
	}
	s.nextAudit += len(records)
	return result, nil
}
