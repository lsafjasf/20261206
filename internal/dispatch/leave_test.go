package dispatch

import (
	"errors"
	"testing"
	"time"
)

func TestLeaveAutomaticallyRequeuesAndReassignsUnfinishedTasks(t *testing.T) {
	tasks := []Task{
		{
			ID:                  "t-reassign",
			Title:               "支付复核",
			RequiredSpecialties: []string{"支付"},
			Risk:                RiskHigh,
			State:               TaskInReview,
			AssigneeID:          "r-1",
			Version:             2,
			CreatedAt:           fixedNow.Add(-2 * time.Hour),
		},
		{
			ID:                  "t-queue",
			Title:               "关键风控复核",
			RequiredSpecialties: []string{"风控"},
			Risk:                RiskCritical,
			State:               TaskInReview,
			AssigneeID:          "r-1",
			Version:             2,
			CreatedAt:           fixedNow.Add(-time.Hour),
		},
	}
	service, archive := testService(t, tasks)
	result, err := service.Leave("r-1", "supervisor", "临时离岗")
	if err != nil {
		t.Fatalf("leave: %v", err)
	}
	if result.State != ReviewerOnLeave || result.Reassigned != 1 || result.Queued != 1 {
		t.Fatalf("leave result = %+v", result)
	}
	if len(result.RecordIDs) != 2 || len(result.Impacted) != 2 {
		t.Fatalf("impacted/records = %+v", result)
	}

	reassigned, err := service.Decision("t-reassign")
	if err != nil {
		t.Fatalf("decision reassigned: %v", err)
	}
	if reassigned.Task.AssigneeID != "r-2" || reassigned.Task.Version != 4 {
		t.Fatalf("reassigned task = %+v", reassigned.Task)
	}
	queued, err := service.Decision("t-queue")
	if err != nil {
		t.Fatalf("decision queued: %v", err)
	}
	if queued.Task.State != TaskQueued || queued.Task.AssigneeID != "" || queued.Task.Version != 3 {
		t.Fatalf("queued task = %+v", queued.Task)
	}

	var leavingWorkload WorkloadRecord
	for _, workload := range service.Workloads() {
		if workload.ReviewerID == "r-1" {
			leavingWorkload = workload
		}
	}
	if leavingWorkload.Source != "fixture/workloads.json" ||
		leavingWorkload.ProcessingStatus != "reprocessed" ||
		leavingWorkload.State != "on_leave" {
		t.Fatalf("workload provenance/state = %+v", leavingWorkload)
	}

	records := archive.List("")
	if len(records) != 2 {
		t.Fatalf("audit records = %d, want 2", len(records))
	}
	var reassignRecord, queueRecord *AuditRecord
	for index := range records {
		if records[index].Outcome == "reassigned" {
			reassignRecord = &records[index]
		}
		if records[index].Outcome == "queued" {
			queueRecord = &records[index]
		}
	}
	if reassignRecord == nil || queueRecord == nil {
		t.Fatalf("missing leave audit outcomes: %+v", records)
	}
	if len(reassignRecord.LoadSnapshot.Diff) != 2 {
		t.Fatalf("leave queue diff = %+v", reassignRecord.LoadSnapshot.Diff)
	}
	if queueRecord.TaskLocks[0].After.State != TaskQueued {
		t.Fatalf("queued task lock = %+v", queueRecord.TaskLocks[0])
	}

	if _, err := service.Leave("r-1", "supervisor", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("second leave error = %v, want conflict", err)
	}
}

func TestRiskLimitBlocksIneligibleCandidate(t *testing.T) {
	service, _ := testService(t, []Task{{
		ID:                  "t-critical",
		Title:               "关键复核",
		RequiredSpecialties: []string{"风控"},
		Risk:                RiskCritical,
		State:               TaskPending,
		Version:             1,
		CreatedAt:           fixedNow,
	}})
	_, err := service.Assign("t-critical", "r-3", "coordinator", "")
	if !errors.Is(err, ErrNoCandidate) {
		t.Fatalf("assign error = %v, want no candidate", err)
	}
	decision, err := service.Decision("t-critical")
	if err != nil {
		t.Fatalf("decision: %v", err)
	}
	if decision.RecommendedReviewerID != "r-1" {
		t.Fatalf("recommended = %s, want r-1", decision.RecommendedReviewerID)
	}
	if len(decision.Candidates[0].RejectionReasons) == 0 && decision.Candidates[0].ReviewerID != "r-1" {
		t.Fatalf("expected itemized rejection: %+v", decision.Candidates[0])
	}
}
