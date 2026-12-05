package migrate

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"

	"vectormigrate/internal/hashx"
	"vectormigrate/internal/index"
)

// LifecycleUID ties the report to the feedback task id.
const LifecycleUID = "4-0052"

// RunLifecycle executes the full reproducible narrative:
// plan with an injected shard failure -> partial run while v1 keeps serving
// -> migrating-phase snapshot-bound queries -> blocked cutover -> retry ->
// cutover to v2 inside the rollback window -> v2 latency workload ->
// rollback using retained old values -> v1 workload. It writes every JSON
// artifact and returns a report with explicit invariant checks.
func (o *Orchestrator) RunLifecycle(cfg LifecycleConfig) (*ScenarioReport, error) {
	seed := cfg.Seed
	if seed == 0 {
		seed = o.cfg.Seed
	}
	batchSize := cfg.BatchSize
	if batchSize <= 0 {
		batchSize = o.cfg.BatchSize
	}
	windowSeconds := cfg.WindowSeconds
	if windowSeconds <= 0 {
		windowSeconds = o.cfg.WindowSeconds
	}
	reps := cfg.Repetitions
	if reps <= 0 {
		reps = 20
	}
	failShards := cfg.FailShards
	if failShards == nil {
		failShards = []string{"shard-2"}
	}
	runID := fmt.Sprintf("run-%d", seed)
	manifest := o.Manifest()

	report := &ScenarioReport{
		UID:       LifecycleUID,
		Scenario:  "vector-index-expansion-migration",
		RunID:     runID,
		Seed:      seed,
		ClockMode: clockMode(o.clock),
		StartedAt: o.clock.Now(),
		Checks:    []Check{},
		Events:    []Event{},
		Artifacts: []ArtifactFile{},
	}
	seq := 0
	addEvent := func(kind, message string) {
		seq++
		report.Events = append(report.Events, Event{Seq: seq, At: o.clock.Now(), Kind: kind, Message: message})
	}
	check := func(name string, ok bool, detail string) {
		report.Checks = append(report.Checks, Check{Name: name, OK: ok, Detail: detail})
	}

	if err := o.Reset(); err != nil {
		return nil, err
	}
	addEvent("reset", "baseline restored: old index v1 serving all shards")

	dims := append([]int(nil), manifest.Dimensions...)
	check("mock_reads_multiple_dimensions",
		reflect.DeepEqual(dims, []int{8, 16, 32, 64}) && manifest.TotalVectors == 296,
		fmt.Sprintf("dimensions=%v totalVectors=%d", dims, manifest.TotalVectors))

	plan, err := o.Plan(PlanRequest{
		RunID: runID, Seed: seed, BatchSize: batchSize,
		FailShards: failShards, WindowSeconds: windowSeconds,
	})
	if err != nil {
		return nil, err
	}
	addEvent("plan", fmt.Sprintf("plan: %d batches x size %d, failShards=%v", plan.BatchCount, batchSize, failShards))
	check("migration_batches_planned", plan.BatchCount == 3 && plan.ShardCount == 6,
		fmt.Sprintf("batchCount=%d shardCount=%d", plan.BatchCount, plan.ShardCount))

	newDS, ok := o.Mock().Dataset(NewSnapshotID)
	if !ok {
		return nil, fmt.Errorf("lifecycle: new snapshot %s missing", NewSnapshotID)
	}
	checksumOK := true
	for _, b := range plan.Batches {
		recomputed := ComputeBatchChecksum(runID, b.ID, b.Seq, newDS, b.ShardIDs, index.V2)
		if recomputed != b.Checksum {
			checksumOK = false
		}
	}
	check("batch_checksums_reproducible", checksumOK, "batch SHA-256 payload checksums recomputed from mock match the plan")

	runResult, err := o.Run()
	if err != nil {
		return nil, err
	}
	addEvent("run", fmt.Sprintf("first execution: status=%s migrated=%d failed=%d",
		runResult.Status, runResult.Counts.ShardsMigrated, runResult.Counts.ShardsFailed))
	check("partial_failure_isolates_one_shard",
		runResult.Counts.ShardsFailed == 1 && runResult.Counts.ShardsMigrated == 5 &&
			len(runResult.Batches) == 3 && runResult.Batches[1].Status == StatusFailed,
		fmt.Sprintf("counts=%+v batch2=%s", runResult.Counts, runResult.Batches[1].Status))

	afterRun := o.Comparison()
	check("old_index_keeps_serving_after_partial_failure",
		afterRun.Old.LoadedVectors == 108 && afterRun.Routing.ActiveVersion == index.V1,
		fmt.Sprintf("oldLoadedVectors=%d active=%s phase=%s", afterRun.Old.LoadedVectors, afterRun.Routing.ActiveVersion, afterRun.Routing.Phase))

	migrating := evalSpecs(o, []string{"q-old-d8-01", "q-old-d8-02"}, reps, seed+100)
	groupMigrating := buildLatencyGroup(PhaseMigrating, index.V1, migrating)
	rejectedMigrating := evalSpecs(o, []string{"q-new-d32-01", "q-feed-d16", "q-probe-d64"}, reps, seed+200)
	check("migration_queries_hit_only_v1",
		allResultsVersion(migrating, index.V1) && allResultsOK(migrating) &&
			allResultsCode(rejectedMigrating, "dimension_mismatch") && allResultsNoMatches(rejectedMigrating),
		fmt.Sprintf("v1Hits=%d rejectedCrossDim=%d", len(migrating), len(rejectedMigrating)))
	check("pre_expansion_results_bound_to_old_snapshot",
		allBoundToSnapshot(migrating, OldSnapshotID, manifest.FileSHA256, 8),
		"all migrating-phase results bind snap-old-d8 with mock file SHA-256 and dim 8")

	_, guardErr := o.Cutover("guard probe while shard-2 failed")
	check("cutover_blocked_until_all_shards_ok", isFaultCode(guardErr, "migration_not_complete"), faultDetail(guardErr))
	addEvent("cutover_guard", "cutover attempted during partial failure and rejected")

	retryResult, err := o.Retry()
	if err != nil {
		return nil, err
	}
	addEvent("retry", fmt.Sprintf("retry failed batches: status=%s migrated=%d failed=%d",
		retryResult.Status, retryResult.Counts.ShardsMigrated, retryResult.Counts.ShardsFailed))
	finalView := o.StateView()
	shard2 := findShardState(finalView.Shards, "shard-2")
	check("retry_recovers_failed_shard",
		retryResult.Counts.ShardsFailed == 0 && retryResult.Counts.ShardsMigrated == 6 &&
			shard2 != nil && shard2.State == StatusMigrated && shard2.Attempts >= 2,
		fmt.Sprintf("counts=%+v shard2Attempts=%d", retryResult.Counts, shard2.Attempts))
	if err := o.PersistComparison(); err != nil {
		return nil, err
	}

	cutView, err := o.Cutover("scheduled expansion cutover")
	if err != nil {
		return nil, err
	}
	addEvent("cutover", "atomic route switch published: active v1 -> v2")
	check("cutover_switches_single_version",
		cutView.ActiveVersion == index.V2 && allRoutesVersion(cutView.Router.Routes, index.V2, 6),
		fmt.Sprintf("active=%s routes=%d phase=%s", cutView.ActiveVersion, len(cutView.Router.Routes), cutView.Phase))

	o.clock.Advance(120 * time.Second)
	addEvent("window", "virtual clock advanced +120s inside the 1800s rollback window")

	newResults := evalSpecs(o, []string{"q-new-d32-01", "q-new-d32-02"}, reps, seed+300)
	groupNew := buildLatencyGroup(PhaseCutoverWindow, index.V2, newResults)
	rejectedCutover := evalSpecs(o, []string{"q-old-d8-01"}, reps, seed+310)
	check("post_cutover_results_bound_to_new_snapshot",
		allBoundToSnapshot(newResults, NewSnapshotID, manifest.FileSHA256, 32),
		"all cutover-window results bind snap-new-d32 with mock file SHA-256 and dim 32")
	check("post_cutover_queries_hit_only_v2",
		allResultsVersion(newResults, index.V2) && allResultsOK(newResults) &&
			allResultsCode(rejectedCutover, "dimension_mismatch"),
		"dim-8 query after cutover is rejected against active v2 instead of falling back to v1")

	rbView, err := o.Rollback("rollback window drill")
	if err != nil {
		return nil, err
	}
	addEvent("rollback", "rollback succeeded inside window; v1 routing restored from retained points")
	check("rollback_restores_old_version",
		rbView.ActiveVersion == index.V1 && allRoutesVersion(rbView.Router.Routes, index.V1, 6) &&
			rbView.RollbackWindow.Status == StatusUsed,
		fmt.Sprintf("active=%s window=%s", rbView.ActiveVersion, rbView.RollbackWindow.Status))

	retained := true
	retainDetail := ""
	for _, st := range rbView.Shards {
		if st.Old.IndexVersion != index.V1 || st.Old.State != StatusServing ||
			st.Old.SourceSnapshot.ID != OldSnapshotID || st.Old.Dim != 8 ||
			st.Old.VectorCount != 18 || st.Old.ShardCapacity != OldShardCapacity {
			retained = false
			retainDetail = fmt.Sprintf("shard %s old values drifted: %+v", st.ShardID, st.Old)
			break
		}
		point := findPoint(rbView.RollbackPoints, st.RollbackPointID)
		if point == nil || point.Old.SourceSnapshot.FileSHA256 != manifest.FileSHA256 || point.Status != StatusUsed {
			retained = false
			retainDetail = fmt.Sprintf("rollback point %s missing or not used", st.RollbackPointID)
			break
		}
	}
	if retained {
		retainDetail = "all 6 shard states and rollback points still carry immutable v1/8d old values (18 vectors, capacity 20)"
	}
	check("rollback_points_retain_old_values", retained, retainDetail)

	_, duplicateErr := o.Rollback("duplicate rollback probe")
	check("duplicate_rollback_is_guarded", isFaultCode(duplicateErr, "already_rolled_back"), faultDetail(duplicateErr))

	rolledBack := evalSpecs(o, []string{"q-old-d8-01", "q-old-d8-02"}, reps, seed+400)
	groupRolledBack := buildLatencyGroup(PhaseRolledBack, index.V1, rolledBack)
	check("rolled_back_results_rebind_old_snapshot",
		allBoundToSnapshot(rolledBack, OldSnapshotID, manifest.FileSHA256, 8) &&
			allResultsVersion(rolledBack, index.V1),
		"queries after rollback again bind the pre-expansion old snapshot")

	latencyReport := &LatencyReport{
		RunID:       runID,
		GeneratedAt: o.clock.Now(),
		Seed:        seed,
		Repetitions: reps,
		Groups:      []LatencyGroup{groupMigrating, groupNew, groupRolledBack},
		Results:     append(append(append([]QueryResult{}, migrating...), newResults...), rolledBack...),
		Rejected:    append(append([]QueryResult{}, rejectedMigrating...), rejectedCutover...),
	}
	if err := o.store.Write(ArtifactLatency, latencyReport); err != nil {
		return nil, err
	}
	queryArtifact := QueryArtifact{
		RunID: runID, GeneratedAt: latencyReport.GeneratedAt,
		Results: latencyReport.Results, Rejected: latencyReport.Rejected,
	}
	if err := o.store.Write(ArtifactQueryResults, queryArtifact); err != nil {
		return nil, err
	}

	finalView = o.StateView()
	report.FinalPhase = finalView.Phase
	report.FinalActiveVersion = finalView.ActiveVersion
	report.Counts = finalView.Counts
	report.FinishedAt = o.clock.Now()

	for _, name := range []string{
		ArtifactComparison, ArtifactPlan, ArtifactBatches, ArtifactShardStates,
		ArtifactRollbackPoints, ArtifactQueryResults, ArtifactLatency,
	} {
		af, err := o.artifactFile(name)
		if err != nil {
			return nil, err
		}
		report.Artifacts = append(report.Artifacts, af)
	}
	report.OK = true
	for _, ch := range report.Checks {
		if !ch.OK {
			report.OK = false
		}
	}
	if err := o.store.Write(ArtifactReport, report); err != nil {
		return nil, err
	}
	return report, nil
}

func evalSpecs(o *Orchestrator, ids []string, reps int, seedBase int64) []QueryResult {
	out := make([]QueryResult, 0, len(ids))
	for i, id := range ids {
		req := QueryRequest{QueryID: id, Repetitions: reps, Seed: seedBase + int64(i), TopK: 3}
		out = append(out, *o.EvaluateQuery(req))
	}
	return out
}

func (o *Orchestrator) artifactFile(name string) (ArtifactFile, error) {
	data, err := os.ReadFile(o.store.Path(name))
	if err != nil {
		return ArtifactFile{}, err
	}
	return ArtifactFile{Name: name, Bytes: int64(len(data)), SHA256: hashx.SHA256Hex(data)}, nil
}

func clockMode(c *Clock) string {
	if c != nil && c.Virtual() {
		return "fixed-virtual"
	}
	return "wall"
}

func findShardState(shards []*ShardState, id string) *ShardState {
	for _, st := range shards {
		if st.ShardID == id {
			return st
		}
	}
	return nil
}

func findPoint(points []*RollbackPoint, id string) *RollbackPoint {
	for _, p := range points {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func allResultsOK(rs []QueryResult) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if !r.OK {
			return false
		}
	}
	return true
}

func allResultsVersion(rs []QueryResult, v index.Version) bool {
	for _, r := range rs {
		if r.ActiveVersion != v {
			return false
		}
	}
	return len(rs) > 0
}

func allResultsCode(rs []QueryResult, code string) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if r.OK || r.ErrorCode != code {
			return false
		}
	}
	return true
}

func allResultsNoMatches(rs []QueryResult) bool {
	for _, r := range rs {
		if len(r.Matches) != 0 {
			return false
		}
	}
	return true
}

func allBoundToSnapshot(rs []QueryResult, snapshotID, fileSHA string, dim int) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if !r.SnapshotBound || r.SourceSnapshot.ID != snapshotID ||
			r.SourceSnapshot.FileSHA256 != fileSHA || r.SourceSnapshot.Dim != dim {
			return false
		}
	}
	return true
}

func allRoutesVersion(routes map[string]index.Version, v index.Version, expected int) bool {
	if len(routes) != expected {
		return false
	}
	for _, got := range routes {
		if got != v {
			return false
		}
	}
	return true
}

func isFaultCode(err error, code string) bool {
	var f *Fault
	if errors.As(err, &f) {
		return f.Code == code
	}
	return false
}

func faultDetail(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}
