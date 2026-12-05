package dispatch

import (
	"fmt"
	"sort"
	"strings"
)

const (
	specialtyWeight = 45.0
	loadWeight      = 35.0
	riskWeight      = 20.0
)

func normalizedSpecialty(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func specialtyCoverage(required, offered []string) ([]string, []string) {
	have := make(map[string]struct{}, len(offered))
	for _, item := range offered {
		have[normalizedSpecialty(item)] = struct{}{}
	}
	matched := make([]string, 0, len(required))
	missing := make([]string, 0, len(required))
	for _, item := range required {
		if _, ok := have[normalizedSpecialty(item)]; ok {
			matched = append(matched, item)
		} else {
			missing = append(missing, item)
		}
	}
	return matched, missing
}

func candidateEligibility(reviewer Reviewer, task Task, queue QueueOccupancy, matched, missing []string) []string {
	var reasons []string
	if reviewer.State != ReviewerActive {
		reasons = append(reasons, fmt.Sprintf("人员状态为 %s，不可接单", reviewer.State))
	}
	if len(task.RequiredSpecialties) > 0 && len(matched) == 0 {
		reasons = append(reasons, "未匹配任务要求的任何专长")
	}
	if reviewer.MaxRisk.Rank() < task.Risk.Rank() {
		reasons = append(reasons, fmt.Sprintf("风险权限 %s 低于任务等级 %s", reviewer.MaxRisk, task.Risk))
	}
	if queue.Available <= 0 {
		reasons = append(reasons, fmt.Sprintf("队列已满（%d/%d）", queue.Active, queue.Capacity))
	}
	return reasons
}

func evaluateCandidate(reviewer Reviewer, task Task, queue QueueOccupancy) CandidateEvaluation {
	matched, missing := specialtyCoverage(task.RequiredSpecialties, reviewer.Specialties)
	specialtyScore := specialtyWeight
	specialtyDetail := "任务无专长要求"
	if len(task.RequiredSpecialties) > 0 {
		specialtyScore = specialtyWeight * float64(len(matched)) / float64(len(task.RequiredSpecialties))
		specialtyDetail = fmt.Sprintf("专长匹配 %d/%d（%s）", len(matched), len(task.RequiredSpecialties), joined(matched))
	}

	queue.Available = max(0, queue.Capacity-queue.Active)
	queue.Utilization = 0
	if queue.Capacity > 0 {
		queue.Utilization = round1(float64(queue.Active)/float64(queue.Capacity)*1000) / 1000
	}
	queue.UtilizationPct = percent(queue.Utilization)

	rejections := candidateEligibility(reviewer, task, queue, matched, missing)
	effectiveUtilization := min(1.0, max(0.0, queue.Utilization))
	scores := ScoreBreakdown{
		Specialty: round1(specialtyScore),
		Load:      round1(loadWeight * (1 - effectiveUtilization)),
		Risk:      round1(riskWeight * float64(reviewer.MaxRisk.Rank()) / float64(RiskCritical.Rank())),
	}
	if len(rejections) == 0 {
		scores.Total = round1(scores.Specialty + scores.Load + scores.Risk)
	}

	rationale := []string{
		fmt.Sprintf("%s，得分 %.1f/%.1f", specialtyDetail, scores.Specialty, specialtyWeight),
		fmt.Sprintf("当前负载 %d/%d（%s），剩余 %d，负载得分 %.1f/%.1f", queue.Active, queue.Capacity, queue.UtilizationPct, queue.Available, scores.Load, loadWeight),
		fmt.Sprintf("风险权限 %s，任务等级 %s，风险得分 %.1f/%.1f", reviewer.MaxRisk, task.Risk, scores.Risk, riskWeight),
	}
	if len(rejections) == 0 {
		rationale = append(rationale, fmt.Sprintf("综合得分 %.1f，满足全部硬性条件", scores.Total))
	}

	return CandidateEvaluation{
		ReviewerID:       reviewer.ID,
		Name:             reviewer.Name,
		Eligible:         len(rejections) == 0,
		TaskRisk:         task.Risk,
		MaxRisk:          reviewer.MaxRisk,
		Specialties:      append([]string(nil), reviewer.Specialties...),
		SpecialtyMatched: matched,
		SpecialtyMissing: missing,
		Queue:            queue,
		Scores:           scores,
		Rationale:        rationale,
		RejectionReasons: rejections,
	}
}

func evaluateCandidates(task Task, reviewers []Reviewer, queues map[string]QueueOccupancy) []CandidateEvaluation {
	candidates := make([]CandidateEvaluation, 0, len(reviewers))
	for _, reviewer := range reviewers {
		candidates = append(candidates, evaluateCandidate(reviewer, task, queues[reviewer.ID]))
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.Eligible != right.Eligible {
			return left.Eligible
		}
		if left.Scores.Total != right.Scores.Total {
			return left.Scores.Total > right.Scores.Total
		}
		if left.Queue.Active != right.Queue.Active {
			return left.Queue.Active < right.Queue.Active
		}
		return left.ReviewerID < right.ReviewerID
	})
	for i := range candidates {
		candidates[i].Rank = i + 1
	}
	return candidates
}

func bestCandidate(candidates []CandidateEvaluation, excludedReviewerID string) (CandidateEvaluation, bool) {
	for _, candidate := range candidates {
		if candidate.Eligible && candidate.ReviewerID != excludedReviewerID {
			return candidate, true
		}
	}
	return CandidateEvaluation{}, false
}

func transferTargets(candidates []CandidateEvaluation, currentReviewerID string, limit int) []TransferTarget {
	targets := make([]TransferTarget, 0, limit)
	for _, candidate := range candidates {
		if !candidate.Eligible || candidate.ReviewerID == currentReviewerID {
			continue
		}
		targets = append(targets, TransferTarget{
			ReviewerID: candidate.ReviewerID,
			Name:       candidate.Name,
			Score:      candidate.Scores.Total,
			Available:  candidate.Queue.Available,
			MaxRisk:    candidate.MaxRisk,
			Rationale:  fmt.Sprintf("专长 %d/%d，队列余量 %d，综合得分 %.1f", len(candidate.SpecialtyMatched), len(candidate.SpecialtyMatched)+len(candidate.SpecialtyMissing), candidate.Queue.Available, candidate.Scores.Total),
		})
		if len(targets) == limit {
			break
		}
	}
	return targets
}

func queueSummary(tasks []Task) QueueSummary {
	var summary QueueSummary
	for _, task := range tasks {
		switch task.State {
		case TaskPending:
			summary.Pending++
		case TaskQueued:
			summary.Queued++
		case TaskInReview:
			summary.InReview++
		}
		if task.State != TaskInReview && task.State.Unfinished() && task.Risk.Rank() >= RiskHigh.Rank() {
			summary.UnassignedHighRisk++
		}
	}
	return summary
}
