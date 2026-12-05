package replan

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// IsLateResult reports whether err is the stale-result sentinel.
func IsLateResult(err error) bool { return errors.Is(err, ErrLateResult) }

// ScenarioReport is the observable trace of the scripted conflicting-plan
// scenario: v1 executes reads and blocks on an in-flight write, the user
// revises to v2, reconciliation revokes the affected write and the executor
// continues under v2 with preserved reads.
type ScenarioReport struct {
	RunID             string                `json:"run_id"`
	SnapshotID        string                `json:"snapshot_id"`
	SnapshotStatus    string                `json:"snapshot_status"`
	GatewayCalls      []string              `json:"gateway_calls"`
	Compensations     []string              `json:"compensations"`
	FinalNodes        map[string]NodeRecord `json:"final_nodes"`
	Events            []Event               `json:"events"`
	PreservedReads    []string              `json:"preserved_reads"`
	Decisions         []Decision            `json:"decisions"`
	Locks             []Lock                `json:"locks"`
	RollbackPoints    []RollbackPoint       `json:"rollback_points"`
	SideEffects       []SideEffect          `json:"side_effects"`
	EvidenceCount     int                   `json:"evidence_count"`
	LateResultsReject int                   `json:"late_results_rejected"`
	ReadACalls        int                   `json:"read_a_calls"`
	ReadLockCalls     int                   `json:"read_lock_calls"`
	WOldCompensated   bool                  `json:"w_old_compensated"`
	StaleBlockedWrite bool                  `json:"stale_blocked_write"`
}

// RunConflictScenario drives the full barrier flow against the given store
// and permission store using a scripted gateway. It is used by the
// POST /mock/scenario endpoint and by tests.
func RunConflictScenario(ctx context.Context, st *Store, az *PermissionStore) (*ScenarioReport, error) {
	if az == nil {
		az = NewPermissionStore()
	}
	az.Seed(MockScopes...)
	gw := NewScriptedGateway()
	e := NewEngine(st, az, gw)
	runID := fmt.Sprintf("mock-scenario-%d", time.Now().UnixNano())
	if _, _, err := e.CreateRun(CreateRunRequest{ID: runID, Operator: "mock", Plan: MockPlanV1()}); err != nil {
		return nil, err
	}
	if _, err := e.AddLock(runID, "read-lock", "人工锁定配置读取", "user-lin"); err != nil {
		return nil, err
	}
	if _, err := e.AddLock(runID, "read-lock", "重复锁定提交", "user-lin"); err != nil {
		return nil, err
	}

	// The monthly write is the in-flight side effect that waits for
	// reconciliation.
	gw.Hold("w-old")

	runErr := make(chan error, 1)
	var cp *Checkpoint
	go func() {
		out, err := e.Run(ctx, runID, "executor")
		if err != nil {
			runErr <- err
			return
		}
		cp = out
		runErr <- nil
	}()

	select {
	case <-gw.Entered:
	case <-time.After(5 * time.Second):
		gw.ReleaseAll()
		return nil, fmt.Errorf("scenario: 等待 w-old 进入在途状态超时")
	}
	waitForCondition(2*time.Second, func() bool { return len(st.SideEffectsFor(runID)) > 0 })

	if _, err := e.Revise(runID, ReviseRequest{
		GoalText: MockPlanV2().Goal.Text, Operator: "user-lin", Plan: MockPlanV2(),
	}); err != nil {
		gw.ReleaseAll()
		return nil, fmt.Errorf("scenario: revise 失败: %w", err)
	}

	// Reconciliation is complete; release the in-flight side effect so its
	// settlement applies the revoke/compensation verdict.
	gw.Release("w-old")
	select {
	case err := <-runErr:
		if err != nil {
			return nil, fmt.Errorf("scenario: run 失败: %w", err)
		}
	case <-time.After(10 * time.Second):
		gw.ReleaseAll()
		return nil, fmt.Errorf("scenario: 等待执行完成超时")
	}
	_ = cp

	// Late old-version results arrive after reconciliation: evidence only.
	lateRejected := 0
	if _, err := e.SubmitResult(runID, ResultSubmission{
		StepID: "w-down", PlanVersion: "v1.0.0", Output: "late cache refresh from old agent", Operator: "old-agent",
	}); IsLateResult(err) {
		lateRejected++
	}
	if _, err := e.SubmitResult(runID, ResultSubmission{
		StepID: "w-old", PlanVersion: "v1.0.0", Output: "duplicate old monthly write result", Operator: "old-agent",
	}); IsLateResult(err) {
		lateRejected++
	}

	finalCP := st.LoadCheckpoint(runID)
	snaps := st.SnapshotsFor(runID)
	latest := snaps[len(snaps)-1]
	rb := st.RollbacksFor(runID)
	ses := st.SideEffectsFor(runID)
	evs := st.EvidenceFor(runID)

	wOldCompensated := false
	for _, r := range rb {
		if r.StepID == "w-old" && r.Status == "compensated" {
			wOldCompensated = true
		}
	}

	return &ScenarioReport{
		RunID: runID, SnapshotID: latest.ID, SnapshotStatus: latest.Status,
		GatewayCalls: gw.CallsSnapshot(), Compensations: gw.CompensatedSnapshot(),
		FinalNodes: finalCP.Nodes, Events: finalCP.Events,
		PreservedReads: latest.PreservedReads, Decisions: latest.Decisions,
		Locks: latest.Locks, RollbackPoints: rb, SideEffects: ses,
		EvidenceCount: len(evs), LateResultsReject: lateRejected,
		ReadACalls: gw.CallCount("read-a"), ReadLockCalls: gw.CallCount("read-lock"),
		WOldCompensated: wOldCompensated, StaleBlockedWrite: gw.CallCount("w-down") == 0,
	}, nil
}

func waitForCondition(timeout time.Duration, fn func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return fn()
}
