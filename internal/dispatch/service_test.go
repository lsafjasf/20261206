package dispatch

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)

func testService(t *testing.T, tasks []Task) (*Service, *Archive) {
	t.Helper()
	reviewers := []Reviewer{
		{ID: "r-1", Name: "甲", Specialties: []string{"支付", "风控"}, Capacity: 4, MaxRisk: RiskCritical, State: ReviewerActive},
		{ID: "r-2", Name: "乙", Specialties: []string{"支付"}, Capacity: 3, MaxRisk: RiskHigh, State: ReviewerActive},
		{ID: "r-3", Name: "丙", Specialties: []string{"风控"}, Capacity: 2, MaxRisk: RiskMedium, State: ReviewerActive},
	}
	workloads := make([]WorkloadRecord, 0, len(reviewers))
	for _, reviewer := range reviewers {
		workloads = append(workloads, WorkloadRecord{
			ID:               "wl-" + reviewer.ID,
			ReviewerID:       reviewer.ID,
			Source:           "fixture/workloads.json",
			ProcessingStatus: "applied",
			State:            "active",
			Capacity:         reviewer.Capacity,
			ActiveTasks:      0,
			ObservedAt:       fixedNow,
		})
	}
	archive, err := OpenArchive(filepath.Join(t.TempDir(), "archive.json"))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	service, err := NewService(Seed{Reviewers: reviewers, Tasks: tasks, Workloads: workloads}, archive)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	service.now = func() time.Time { return fixedNow }
	return service, archive
}

func pendingTask(id string) Task {
	return Task{
		ID:                  id,
		Title:               "复核 " + id,
		RequiredSpecialties: []string{"支付"},
		Risk:                RiskHigh,
		State:               TaskPending,
		Version:             1,
		CreatedAt:           fixedNow.Add(-time.Hour),
		UpdatedAt:           fixedNow.Add(-time.Hour),
	}
}

func TestDecisionReturnsItemizedCandidatesAndTransferTargets(t *testing.T) {
	tasks := []Task{
		pendingTask("t-free"),
		{
			ID:                  "t-locked",
			Title:               "已锁定复核",
			RequiredSpecialties: []string{"支付"},
			Risk:                RiskHigh,
			State:               TaskInReview,
			AssigneeID:          "r-1",
			Version:             2,
			CreatedAt:           fixedNow.Add(-2 * time.Hour),
		},
	}
	service, _ := testService(t, tasks)
	decision, err := service.Decision("t-locked")
	if err != nil {
		t.Fatalf("decision: %v", err)
	}
	if decision.Task.AssigneeID != "r-1" {
		t.Fatalf("assignee = %s, want r-1", decision.Task.AssigneeID)
	}
	if decision.Queue.InReview != 1 || decision.Queue.Pending != 1 {
		t.Fatalf("queue summary = %+v", decision.Queue)
	}
	if len(decision.AssignmentRationale) == 0 || len(decision.Candidates) != 3 {
		t.Fatalf("rationale/candidates missing: %+v", decision)
	}
	if decision.Candidates[0].Rationale[0] == "" {
		t.Fatal("candidate does not expose itemized rationale")
	}
	var foundRiskRejection bool
	for _, candidate := range decision.Candidates {
		if candidate.ReviewerID == "r-3" && len(candidate.RejectionReasons) > 0 {
			foundRiskRejection = true
		}
	}
	if !foundRiskRejection {
		t.Fatal("expected r-3 rejection reasons")
	}
	if len(decision.TransferTargets) != 1 || decision.TransferTargets[0].ReviewerID != "r-2" {
		t.Fatalf("transfer targets = %+v, want r-2", decision.TransferTargets)
	}
	for _, candidate := range decision.Candidates {
		if candidate.Queue.Source != "fixture/workloads.json" ||
			candidate.Queue.ProcessingStatus != "applied" ||
			candidate.Queue.WorkloadState != "active" {
			t.Fatalf("workload provenance not preserved: %+v", candidate.Queue)
		}
	}
}

func TestAssignAndTransferAreArchivedWithQueueDiff(t *testing.T) {
	service, archive := testService(t, []Task{pendingTask("t-1")})
	result, err := service.Assign("t-1", "r-2", "coordinator", "首轮分配")
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if result.Decision.Task.AssigneeID != "r-2" || result.Decision.Task.State != TaskInReview {
		t.Fatalf("task after assign = %+v", result.Decision.Task)
	}
	records := archive.List("t-1")
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	record := records[0]
	if record.TaskLocks[0].Before.Version != 1 || record.TaskLocks[0].After.Version != 2 {
		t.Fatalf("task lock diff = %+v", record.TaskLocks[0])
	}
	if len(record.LoadSnapshot.Diff) == 0 {
		t.Fatal("queue diff was not retained")
	}
	var found bool
	for _, diff := range record.LoadSnapshot.Diff {
		if diff.ReviewerID == "r-2" && diff.ActiveDelta == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("r-2 queue diff missing: %+v", record.LoadSnapshot.Diff)
	}
	reopened, err := OpenArchive(archive.FilePath())
	if err != nil {
		t.Fatalf("reopen archive: %v", err)
	}
	if len(reopened.List("t-1")) != 1 {
		t.Fatal("archive was not persisted to disk")
	}

	transferred, err := service.Transfer("t-1", "r-1", "coordinator", "专长更匹配")
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if transferred.Decision.Task.AssigneeID != "r-1" || transferred.Decision.Task.Version != 3 {
		t.Fatalf("task after transfer = %+v", transferred.Decision.Task)
	}
	if got := len(archive.List("t-1")); got != 2 {
		t.Fatalf("records after transfer = %d, want 2", got)
	}
}

func TestConcurrentAssignmentHasExactlyOneWinner(t *testing.T) {
	service, archive := testService(t, []Task{pendingTask("t-race")})
	reviewers := []string{"r-1", "r-2", "r-3"}
	start := make(chan struct{})
	results := make(chan error, 60)
	var workers sync.WaitGroup
	for i := 0; i < 60; i++ {
		reviewerID := reviewers[i%len(reviewers)]
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			_, err := service.Assign("t-race", reviewerID, "race", "")
			results <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)

	successes, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrNoCandidate):
			// r-3 cannot handle high risk, but the first request may still win.
			conflicts++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected assignment error: %v", err)
		}
	}
	if successes != 1 || conflicts != 59 {
		t.Fatalf("successes=%d conflicts=%d, want 1/59", successes, conflicts)
	}
	if got := len(archive.List("t-race")); got != 1 {
		t.Fatalf("audit records = %d, want 1", got)
	}
	task := service.Tasks()[0]
	if task.State != TaskInReview || task.Version != 2 {
		t.Fatalf("raced task = %+v", task)
	}
}

func TestAuditFailureRollsBackAssignment(t *testing.T) {
	service, archive := testService(t, []Task{pendingTask("t-rollback")})
	archive.path = filepath.Join(t.TempDir(), "missing", "archive.json")
	if _, err := service.Assign("t-rollback", "r-1", "coordinator", ""); err == nil {
		t.Fatal("assignment should fail when audit cannot be persisted")
	}
	task := service.Tasks()[0]
	if task.State != TaskPending || task.AssigneeID != "" || task.Version != 1 {
		t.Fatalf("task was not rolled back: %+v", task)
	}
}
