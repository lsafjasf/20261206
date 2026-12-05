package dispatch

import (
	"fmt"
	"sort"
	"time"
)

func (s *Service) Decision(taskID string) (Decision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	if !ok {
		return Decision{}, fmt.Errorf("%w: task %q", ErrNotFound, taskID)
	}
	return s.buildDecisionLocked(cloneTask(*task)), nil
}

func (s *Service) buildDecisionLocked(task Task, evaluatedAt ...time.Time) Decision {
	now := s.now().UTC()
	if len(evaluatedAt) > 0 {
		now = evaluatedAt[0]
	}
	queues := s.queuesLocked()
	candidates := evaluateCandidates(task, s.reviewersLocked(), queues)
	decision := Decision{
		EvaluatedAt:   now,
		Task:          cloneTask(task),
		Queue:         queueSummary(s.tasksLocked()),
		Candidates:    candidates,
		EligibleCount: 0,
	}
	for _, candidate := range candidates {
		if candidate.Eligible {
			decision.EligibleCount++
		}
	}

	scoreRule := "评分规则：专长覆盖 45 分、剩余负载 35 分、风险权限 20 分；同分时优先低负载，再按人员编号排序。"
	if task.State == TaskInReview && task.AssigneeID != "" {
		decision.RecommendedReviewerID = task.AssigneeID
		decision.AssignmentRationale = append(decision.AssignmentRationale,
			fmt.Sprintf("任务 %s 已在版本 v%d 锁定给 %s。", task.ID, task.Version, task.AssigneeID),
			scoreRule,
		)
		for index := range decision.Candidates {
			candidate := &decision.Candidates[index]
			candidate.Transferable = candidate.Eligible && candidate.ReviewerID != task.AssigneeID
			if candidate.ReviewerID == task.AssigneeID {
				if candidate.Eligible {
					decision.AssignmentRationale = append(decision.AssignmentRationale, selectionReason(*candidate))
				} else {
					decision.AssignmentRationale = append(decision.AssignmentRationale,
						fmt.Sprintf("当前复核人 %s 已不满足条件：%s", candidate.ReviewerID, joined(candidate.RejectionReasons)),
					)
				}
			}
		}
		decision.TransferTargets = transferTargets(decision.Candidates, task.AssigneeID, 3)
		if len(decision.TransferTargets) == 0 {
			decision.AssignmentRationale = append(decision.AssignmentRationale, "当前没有满足硬性条件的可转交对象。")
		} else {
			decision.AssignmentRationale = append(decision.AssignmentRationale,
				fmt.Sprintf("可转交对象 %d 人，按综合得分优先排序。", len(decision.TransferTargets)),
			)
		}
		return decision
	}

	if best, ok := bestCandidate(decision.Candidates, ""); ok {
		decision.RecommendedReviewerID = best.ReviewerID
		decision.AssignmentRationale = append(decision.AssignmentRationale,
			fmt.Sprintf("任务 %s 尚未锁定，建议分配给 %s。", task.ID, best.ReviewerID),
			selectionReason(best),
			scoreRule,
		)
		return decision
	}
	decision.AssignmentRationale = append(decision.AssignmentRationale,
		fmt.Sprintf("任务 %s 尚未锁定，当前没有满足专长、负载与风险硬性条件的复核人。", task.ID),
		scoreRule,
	)
	return decision
}

func selectionReason(candidate CandidateEvaluation) string {
	reason := fmt.Sprintf("分配理由：%s 匹配专长 %s；队列 %d/%d（%s），剩余 %d；风险权限 %s 可覆盖 %s；综合 %.1f 分。",
		candidate.ReviewerID, joined(candidate.SpecialtyMatched), candidate.Queue.Active, candidate.Queue.Capacity,
		candidate.Queue.UtilizationPct, candidate.Queue.Available, candidate.MaxRisk,
		candidate.TaskRisk, candidate.Scores.Total)
	return reason
}

func (s *Service) queuesLocked() map[string]QueueOccupancy {
	result := make(map[string]QueueOccupancy, len(s.reviewers))
	for _, reviewer := range s.reviewers {
		active := 0
		for _, task := range s.tasks {
			if task.State == TaskInReview && task.AssigneeID == reviewer.ID {
				active++
			}
		}
		capacity := reviewer.Capacity
		source := "runtime-task-state"
		processingStatus := "computed"
		workloadState := string(reviewer.State)
		sourceActive := active
		if record, ok := s.workloads[reviewer.ID]; ok {
			if capacity == 0 {
				capacity = record.Capacity
			}
			source = record.Source
			processingStatus = record.ProcessingStatus
			workloadState = record.State
			sourceActive = record.ActiveTasks
		}
		utilization := 0.0
		if capacity > 0 {
			utilization = float64(active) / float64(capacity)
		}
		result[reviewer.ID] = QueueOccupancy{
			ReviewerID:       reviewer.ID,
			ReviewerState:    reviewer.State,
			Capacity:         capacity,
			Active:           active,
			Available:        max(0, capacity-active),
			Utilization:      round1(utilization*1000) / 1000,
			UtilizationPct:   percent(utilization),
			Source:           source,
			ProcessingStatus: processingStatus,
			WorkloadState:    workloadState,
			SourceActive:     sourceActive,
		}
	}
	return result
}

func orderedQueues(queues map[string]QueueOccupancy) []QueueOccupancy {
	result := make([]QueueOccupancy, 0, len(queues))
	for _, queue := range queues {
		result = append(result, queue)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ReviewerID < result[j].ReviewerID })
	return result
}

func queueDiff(before, after []QueueOccupancy) []QueueDiff {
	result := make([]QueueDiff, 0, len(before))
	for _, previous := range before {
		current, ok := findQueue(after, previous.ReviewerID)
		if !ok || previous.Active == current.Active {
			continue
		}
		result = append(result, QueueDiff{
			ReviewerID:  previous.ReviewerID,
			ActiveDelta: current.Active - previous.Active,
			Before:      previous.Active,
			After:       current.Active,
		})
	}
	return result
}

func findQueue(queues []QueueOccupancy, reviewerID string) (QueueOccupancy, bool) {
	for _, queue := range queues {
		if queue.ReviewerID == reviewerID {
			return queue, true
		}
	}
	return QueueOccupancy{}, false
}

func buildSnapshot(before, after map[string]QueueOccupancy, now time.Time) LoadSnapshot {
	beforeList := orderedQueues(before)
	afterList := orderedQueues(after)
	return LoadSnapshot{
		CapturedAt: now,
		Before:     beforeList,
		After:      afterList,
		Diff:       queueDiff(beforeList, afterList),
	}
}
