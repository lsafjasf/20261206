package migrate

import (
	"fmt"
	"time"

	"vectormigrate/internal/index"
	"vectormigrate/internal/vector"
)

// Plan creates (or replaces) the migration plan and captures immutable
// rollback points from the current old-index values.
func (o *Orchestrator) Plan(req PlanRequest) (*Plan, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.planLocked(req)
}

func (o *Orchestrator) planLocked(req PlanRequest) (*Plan, error) {
	batchSize := req.BatchSize
	if batchSize <= 0 {
		batchSize = o.cfg.BatchSize
	}
	windowSeconds := req.WindowSeconds
	if windowSeconds <= 0 {
		windowSeconds = o.cfg.WindowSeconds
	}
	seed := req.Seed
	if seed == 0 {
		seed = o.cfg.Seed
	}
	now := o.clock.Now()
	runID := req.RunID
	if runID == "" {
		runID = "run-" + now.UTC().Format("20060102T150405Z")
	}

	o.resetLocked()
	o.run.RunID = runID
	o.run.Seed = seed
	o.run.BatchSize = batchSize
	o.run.WindowSeconds = windowSeconds
	for _, sid := range req.FailShards {
		o.run.FailSet[sid] = true
	}

	plan, err := BuildPlan(runID, now, seed, batchSize, windowSeconds, req.FailShards,
		o.oldBind, o.newBind, o.newDS)
	if err != nil {
		return nil, err
	}
	o.run.Plan = plan

	for _, b := range plan.Batches {
		for _, sid := range b.ShardIDs {
			st := o.run.Shards[sid]
			st.BatchID = b.ID
			st.UpdatedAt = now
			rbID := fmt.Sprintf("rb-%s-%s", runID, sid)
			st.RollbackPointID = rbID
			o.run.Points = append(o.run.Points, &RollbackPoint{
				ID:                rbID,
				RunID:             runID,
				ShardID:           sid,
				Status:            StatusRetained,
				CreatedAt:         now,
				Old:               st.Old,
				CandidateVersion:  index.V2,
				CandidateSnapshot: o.newBind,
			})
		}
	}
	o.run.Window = RollbackWindow{RunID: runID, Status: StatusPlanned, WindowSeconds: windowSeconds}
	o.publishPhaseLocked(PhasePreExpansion, now)
	o.addEventLocked("plan", fmt.Sprintf("planned %d batches over %d shards (batchSize=%d, injectedFailures=%v)",
		plan.BatchCount, plan.ShardCount, batchSize, plan.FailShards))
	if err := o.writePlanLocked(); err != nil {
		return nil, err
	}
	if err := o.writePointsLocked(); err != nil {
		return nil, err
	}
	if err := o.writeShardsLocked(); err != nil {
		return nil, err
	}
	if err := o.writeComparisonLocked(); err != nil {
		return nil, err
	}
	return plan, nil
}

// Run executes the current plan with the configured failure injection.
func (o *Orchestrator) Run() (*RunResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.run.Plan == nil {
		return nil, fault("no_plan", 409, "no migration plan; create one with POST /api/migration/plan")
	}
	return o.executeAllLocked(o.run.FailSet)
}

// Retry re-executes failed batches without failure injection.
func (o *Orchestrator) Retry() (*RunResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.run.Plan == nil {
		return nil, fault("no_plan", 409, "no migration plan; create one first")
	}
	failed := make([]*Batch, 0)
	for _, b := range o.run.Plan.Batches {
		if b.Status == StatusFailed {
			failed = append(failed, b)
		}
	}
	if len(failed) == 0 {
		o.addEventLocked("retry", "no failed batches to retry")
		return o.runResultLocked(), nil
	}
	o.publishPhaseLocked(PhaseMigrating, o.clock.Now())
	for _, b := range failed {
		if err := o.executeBatchLocked(b, map[string]bool{}); err != nil {
			return nil, err
		}
		if err := o.writeBatchesLocked(); err != nil {
			return nil, err
		}
		if err := o.writeShardsLocked(); err != nil {
			return nil, err
		}
		if err := o.writeComparisonLocked(); err != nil {
			return nil, err
		}
	}
	o.finishExecutionLocked("retry")
	o.addEventLocked("retry", fmt.Sprintf("retried %d failed batch(es); counts=%+v", len(failed), o.countsLocked()))
	if err := o.writeBatchesLocked(); err != nil {
		return nil, err
	}
	if err := o.writeShardsLocked(); err != nil {
		return nil, err
	}
	return o.runResultLocked(), nil
}

func (o *Orchestrator) executeAllLocked(injections map[string]bool) (*RunResult, error) {
	o.publishPhaseLocked(PhaseMigrating, o.clock.Now())
	for _, b := range o.run.Plan.Batches {
		if err := o.executeBatchLocked(b, injections); err != nil {
			return nil, err
		}
		if err := o.writeBatchesLocked(); err != nil {
			return nil, err
		}
		if err := o.writeShardsLocked(); err != nil {
			return nil, err
		}
		if err := o.writeComparisonLocked(); err != nil {
			return nil, err
		}
	}
	o.finishExecutionLocked("run")
	o.addEventLocked("run", fmt.Sprintf("execution finished with batch status=%s counts=%+v", o.overallBatchStatusLocked(), o.countsLocked()))
	if err := o.writeBatchesLocked(); err != nil {
		return nil, err
	}
	if err := o.writeShardsLocked(); err != nil {
		return nil, err
	}
	if err := o.writeComparisonLocked(); err != nil {
		return nil, err
	}
	return o.runResultLocked(), nil
}

func (o *Orchestrator) finishExecutionLocked(_ string) {
	phase := PhaseReadyCutover
	if o.countsLocked().ShardsFailed > 0 || o.overallBatchStatusLocked() == StatusFailed {
		phase = PhasePartialFailed
	}
	o.publishPhaseLocked(phase, o.clock.Now())
}

func (o *Orchestrator) executeBatchLocked(b *Batch, injections map[string]bool) error {
	attempt := b.Attempts + 1
	b.Attempts = attempt
	now := o.clock.Now()
	b.Status = StatusRunning
	if b.StartedAt == nil {
		started := now
		b.StartedAt = &started
	}
	attemptRec := BatchAttempt{Attempt: attempt, StartedAt: now}
	rng := vector.NewRNG(o.run.Seed + int64(b.Seq*1009+attempt*7919))

	latest := make(map[string]*ShardMigrationResult, len(b.Results))
	for _, existing := range b.Results {
		latest[existing.ShardID] = existing
	}

	var duration float64
	for _, sid := range b.ShardIDs {
		st := o.run.Shards[sid]
		st.State = StatusMigrating
		st.Attempts++
		st.UpdatedAt = now

		records := o.newDS.VectorsForShard(sid)
		latencyMS := simulatedTransferMS(rng, len(records), o.newIdx.Dim)
		duration += latencyMS
		result := &ShardMigrationResult{
			ShardID:            sid,
			VectorsRead:        len(records),
			Dim:                o.newIdx.Dim,
			Checksum:           ShardPayloadChecksum(o.newDS, sid),
			SimulatedLatencyMS: latencyMS,
			Attempt:            attempt,
			At:                 o.clock.Now(),
		}

		if injections[sid] {
			result.OK = false
			result.ErrorCode = "mock_transfer_failure"
			result.Error = fmt.Sprintf("injected mock transfer failure for %s; old index shard keeps serving", sid)
			st.State = StatusFailed
			st.LastErrorCode = result.ErrorCode
			st.LastError = result.Error
			attemptRec.FailedShards = append(attemptRec.FailedShards, sid)
			o.addEventLocked("shard_failed", fmt.Sprintf("%s in %s failed (attempt %d); old index unaffected", sid, b.ID, attempt))
		} else {
			if err := o.newIdx.LoadShard(sid, records); err != nil {
				return err
			}
			result.OK = true
			st.State = StatusMigrated
			st.MigratedVersion = index.V2
			st.VectorsMigrated = len(records)
			st.LastErrorCode = ""
			st.LastError = ""
			o.addEventLocked("shard_migrated", fmt.Sprintf("%s migrated %d vectors into staged v2 (attempt %d)", sid, len(records), attempt))
		}
		latest[sid] = result
	}

	b.Results = make([]*ShardMigrationResult, 0, len(b.ShardIDs))
	for _, sid := range b.ShardIDs {
		b.Results = append(b.Results, latest[sid])
	}
	b.Status = StatusSucceeded
	if len(attemptRec.FailedShards) > 0 {
		b.Status = StatusFailed
	}
	b.SimulatedDurationMS = roundMS(duration+120, 3)
	attemptRec.DurationMS = b.SimulatedDurationMS
	attemptRec.OK = b.Status == StatusSucceeded
	b.AttemptLog = append(b.AttemptLog, attemptRec)
	finished := o.clock.Now()
	b.FinishedAt = &finished
	o.clock.Advance(time.Duration(b.SimulatedDurationMS * float64(time.Millisecond)))
	o.addEventLocked("batch_finished", fmt.Sprintf("%s status=%s simulatedDurationMs=%.1f", b.ID, b.Status, b.SimulatedDurationMS))
	return nil
}

// Cutover atomically switches the single active version v1 -> v2 and opens
// the rollback window. It is rejected unless every shard migrated.
func (o *Orchestrator) Cutover(reason string) (*StateView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.run.Plan == nil {
		return nil, fault("no_plan", 409, "no migration plan; create one first")
	}
	counts := o.countsLocked()
	if counts.ShardsFailed > 0 || counts.ShardsMigrated < counts.ShardsTotal || counts.BatchesFailed > 0 {
		return nil, fault("migration_not_complete", 409,
			"cutover rejected: %d/%d shards migrated, %d failed, %d failed batches",
			counts.ShardsMigrated, counts.ShardsTotal, counts.ShardsFailed, counts.BatchesFailed)
	}
	rt := o.router.Current()
	if rt.ActiveVersion == index.V2 && rt.Phase == PhaseCutoverWindow {
		return nil, fault("migration_already_cutover", 409, "cutover already performed; the rollback window is open")
	}
	now := o.clock.Now()
	windowSeconds := o.run.WindowSeconds
	if windowSeconds <= 0 {
		windowSeconds = o.cfg.WindowSeconds
	}
	deadline := now.Add(time.Duration(windowSeconds) * time.Second)
	o.run.Window = RollbackWindow{
		RunID: o.run.RunID, Status: StatusOpen, WindowSeconds: windowSeconds,
		OpenedAt: &now, Deadline: &deadline, Reason: reason,
	}
	o.router.Publish(index.RouteTable{
		ActiveVersion:  index.V2,
		ActiveIndex:    index.NewName,
		Phase:          PhaseCutoverWindow,
		Routes:         index.RouteAll(o.newIdx.ShardIDs(), index.V2),
		UpdatedAt:      now,
		CutoverAt:      &now,
		WindowDeadline: &deadline,
	})
	for _, st := range o.shardSliceLocked() {
		st.ActiveVersion = index.V2
		st.State = StatusServing
		st.UpdatedAt = now
	}
	for _, point := range o.run.Points {
		point.Status = StatusActive
	}
	o.clock.Advance(100 * time.Millisecond)
	o.addEventLocked("cutover", fmt.Sprintf("atomic route switch v1 -> v2; rollback window %ds deadline=%s", windowSeconds, deadline.Format(time.RFC3339)))
	if err := o.writeShardsLocked(); err != nil {
		return nil, err
	}
	if err := o.writePointsLocked(); err != nil {
		return nil, err
	}
	if err := o.writeComparisonLocked(); err != nil {
		return nil, err
	}
	view := o.stateViewLocked()
	return &view, nil
}

// Rollback restores v1 routing from the retained old-value rollback points,
// but only inside the open rollback window.
func (o *Orchestrator) Rollback(reason string) (*StateView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.run.Plan == nil {
		return nil, fault("no_plan", 409, "no migration plan; create one first")
	}
	rt := o.router.Current()
	if o.run.Window.Status == StatusUsed || rt.Phase == PhaseRolledBack {
		return nil, fault("already_rolled_back", 409, "rollback already performed; old index v1 is active")
	}
	if o.run.Window.Status != StatusOpen || o.run.Window.Deadline == nil {
		return nil, fault("rollback_not_available", 409, "no open rollback window; cutover has not completed")
	}
	now := o.clock.Now()
	if now.After(*o.run.Window.Deadline) {
		window := o.run.Window
		window.Status = StatusExpired
		o.run.Window = window
		_ = o.writePointsLocked()
		o.addEventLocked("rollback_window_expired", fmt.Sprintf("rollback rejected after deadline %s", window.Deadline.Format(time.RFC3339)))
		return nil, fault("rollback_window_closed", 409, "rollback window closed at %s", window.Deadline.Format(time.RFC3339))
	}
	window := o.run.Window
	window.Status = StatusUsed
	rolledBackAt := now
	window.RolledBackAt = &rolledBackAt
	window.Reason = reason
	o.run.Window = window

	o.router.Publish(index.RouteTable{
		ActiveVersion:  index.V1,
		ActiveIndex:    index.OldName,
		Phase:          PhaseRolledBack,
		Routes:         index.RouteAll(o.oldIdx.ShardIDs(), index.V1),
		UpdatedAt:      now,
		CutoverAt:      rt.CutoverAt,
		WindowDeadline: rt.WindowDeadline,
	})
	for _, st := range o.shardSliceLocked() {
		st.ActiveVersion = index.V1
		st.State = StatusRestored
		st.UpdatedAt = now
	}
	for _, point := range o.run.Points {
		point.Status = StatusUsed
	}
	o.addEventLocked("rollback", "rollback inside window restored v1 from retained old values: "+reason)
	if err := o.writeShardsLocked(); err != nil {
		return nil, err
	}
	if err := o.writePointsLocked(); err != nil {
		return nil, err
	}
	if err := o.writeComparisonLocked(); err != nil {
		return nil, err
	}
	view := o.stateViewLocked()
	return &view, nil
}

func (o *Orchestrator) publishPhaseLocked(phase string, now time.Time) {
	table := o.router.Current()
	table.Phase = phase
	table.UpdatedAt = now
	o.router.Publish(table)
}

func (o *Orchestrator) addEventLocked(kind, message string) {
	o.run.EventSeq++
	o.run.Events = append(o.run.Events, Event{
		Seq:     o.run.EventSeq,
		At:      o.clock.Now(),
		Kind:    kind,
		Message: message,
	})
}

func (o *Orchestrator) runResultLocked() *RunResult {
	return &RunResult{
		RunID:   o.run.RunID,
		Status:  o.overallBatchStatusLocked(),
		Counts:  o.countsLocked(),
		Batches: o.run.Plan.Batches,
		Plan:    o.run.Plan,
	}
}

func (o *Orchestrator) stateViewLocked() StateView {
	points := o.run.Points
	if points == nil {
		points = []*RollbackPoint{}
	}
	return StateView{
		RunID:          o.currentRunIDLocked(),
		Phase:          o.router.Current().Phase,
		ActiveVersion:  o.router.Current().ActiveVersion,
		Router:         o.router.Current(),
		Counts:         o.countsLocked(),
		Shards:         o.shardSliceLocked(),
		RollbackWindow: o.run.Window,
		RollbackPoints: points,
	}
}

// StateView is the thread-safe state snapshot.
func (o *Orchestrator) StateView() StateView {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.stateViewLocked()
}

// CurrentRunID returns the active run id.
func (o *Orchestrator) CurrentRunID() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentRunIDLocked()
}
