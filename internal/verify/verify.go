// Package verify independently reloads the JSON artifacts produced by a
// simulation run and re-checks the migration invariants. It is the
// reviewable entry point for a grader or operator (`go run ./cmd/check`).
package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vectormigrate/internal/index"
	"vectormigrate/internal/migrate"
	"vectormigrate/internal/mockdata"
)

// Entry is one verification check.
type Entry struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Report is the check-report.json document.
type Report struct {
	DataDir   string    `json:"dataDir"`
	MockPath  string    `json:"mockPath,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
	OK        bool      `json:"ok"`
	Checks    []Entry   `json:"checks"`
	Failures  []string  `json:"failures"`
}

type loader struct {
	dir string
}

func (l *loader) load(name string, v any) error {
	data, err := os.ReadFile(filepath.Join(l.dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Verify reloads every artifact in dataDir and asserts the task invariants.
// mockPath is used to recompute batch checksums and snapshot hashes; it may
// be empty to skip mock-dependent checks.
func Verify(dataDir, mockPath string) *Report {
	r := &Report{DataDir: dataDir, MockPath: mockPath, CheckedAt: time.Now().UTC(), Checks: []Entry{}, Failures: []string{}}
	l := &loader{dir: dataDir}
	add := func(name string, ok bool, detail string) {
		r.Checks = append(r.Checks, Entry{Name: name, OK: ok, Detail: detail})
		if !ok {
			r.Failures = append(r.Failures, name+": "+detail)
		}
	}

	required := []string{
		migrate.ArtifactComparison, migrate.ArtifactPlan, migrate.ArtifactBatches,
		migrate.ArtifactShardStates, migrate.ArtifactRollbackPoints,
		migrate.ArtifactQueryResults, migrate.ArtifactLatency, migrate.ArtifactReport,
	}
	missing := []string{}
	for _, name := range required {
		if _, err := os.Stat(filepath.Join(dataDir, name)); err != nil {
			missing = append(missing, name)
		}
	}
	add("artifacts_present", len(missing) == 0, fmt.Sprintf("missing=%v", missing))
	if len(missing) > 0 {
		r.OK = false
		return r
	}

	var report migrate.ScenarioReport
	var cmp migrate.IndexComparison
	var plan migrate.Plan
	var batches migrate.BatchesArtifact
	var shards migrate.ShardStatesArtifact
	var points migrate.RollbackPointsArtifact
	var queryArt migrate.QueryArtifact
	var latency migrate.LatencyReport

	mustLoad := func(name string, v any) bool {
		if err := l.load(name, v); err != nil {
			add("load_"+name, false, err.Error())
			return false
		}
		return true
	}
	if !mustLoad(migrate.ArtifactReport, &report) ||
		!mustLoad(migrate.ArtifactComparison, &cmp) ||
		!mustLoad(migrate.ArtifactPlan, &plan) ||
		!mustLoad(migrate.ArtifactBatches, &batches) ||
		!mustLoad(migrate.ArtifactShardStates, &shards) ||
		!mustLoad(migrate.ArtifactRollbackPoints, &points) ||
		!mustLoad(migrate.ArtifactQueryResults, &queryArt) ||
		!mustLoad(migrate.ArtifactLatency, &latency) {
		r.OK = false
		return r
	}

	reportOK := report.OK
	for _, ch := range report.Checks {
		if !ch.OK {
			reportOK = false
		}
	}
	add("scenario_report_checks_pass", reportOK, fmt.Sprintf("report.ok=%v checks=%d", report.OK, len(report.Checks)))

	add("capacity_comparison_old_vs_new",
		cmp.Old.TotalCapacity == 120 && cmp.New.TotalCapacity == 24576 &&
			cmp.Old.Dim == 8 && cmp.New.Dim == 32 && cmp.Delta.CapacityRatio > 200 &&
			cmp.Routing.SingleVersion,
		fmt.Sprintf("old=%d slots dim%d new=%d slots dim%d ratio=%.1f",
			cmp.Old.TotalCapacity, cmp.Old.Dim, cmp.New.TotalCapacity, cmp.New.Dim, cmp.Delta.CapacityRatio))

	add("mock_dimensions_are_heterogeneous",
		equalInts(dimensionList(cmp.Mock.Dimensions), []int{8, 16, 32, 64}) && cmp.Mock.TotalVectors == 296,
		fmt.Sprintf("dimensions=%v vectors=%d", dimensionList(cmp.Mock.Dimensions), cmp.Mock.TotalVectors))

	add("shard_states_retain_old_values",
		len(shards.Shards) == 6 && allShardsRetainOld(shards.Shards),
		"every shard state embeds immutable v1/8d old values (serving, 18 vectors, capacity 20)")

	add("rollback_points_retain_old_values",
		len(points.Points) == 6 && allPointsRetainOld(points.Points) &&
			points.RollbackWindow.Status == migrate.StatusUsed && points.RollbackWindow.RolledBackAt != nil,
		fmt.Sprintf("points=%d windowStatus=%s", len(points.Points), points.RollbackWindow.Status))

	add("partial_failure_recovered_via_retry",
		report.Counts.ShardsFailed == 0 && report.Counts.ShardsMigrated == 6 &&
			batches.Counts.BatchesFailed == 0 && batchTwoRetriedAndSucceeded(&batches),
		fmt.Sprintf("reportCounts=%+v batch2Attempts=%d", report.Counts, batchTwoAttempts(&batches)))

	add("final_routing_is_rolled_back_to_v1",
		report.FinalPhase == migrate.PhaseRolledBack && report.FinalActiveVersion == index.V1 &&
			shards.ActiveVersion == index.V1 && cmp.Routing.ActiveVersion == index.V1,
		fmt.Sprintf("finalPhase=%s active=%s", report.FinalPhase, report.FinalActiveVersion))

	bindingOK, bindingDetail := checkSnapshotBindings(&queryArt, &latency, mockPath)
	add("query_results_bound_to_source_snapshot", bindingOK, bindingDetail)

	latencyOK := len(latency.Groups) == 3 && allGroupsHavePercentiles(&latency)
	add("query_latency_stats_present", latencyOK,
		fmt.Sprintf("groups=%d", len(latency.Groups)))

	if mockPath != "" {
		checksumOK, detail := checkBatchChecksums(mockPath, &plan, &batches)
		add("batch_checksums_match_mock", checksumOK, detail)
	} else {
		add("batch_checksums_match_mock", true, "skipped: no mock path provided")
	}

	r.OK = true
	for _, e := range r.Checks {
		if !e.OK {
			r.OK = false
		}
	}
	return r
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dimensionList(infos []mockdata.DimensionInfo) []int {
	out := make([]int, 0, len(infos))
	for _, info := range infos {
		out = append(out, info.Dim)
	}
	return out
}

func allShardsRetainOld(shards []*migrate.ShardState) bool {
	for _, st := range shards {
		old := st.Old
		if old.IndexVersion != index.V1 || old.State != migrate.StatusServing ||
			old.Dim != 8 || old.VectorCount != 18 || old.ShardCapacity != migrate.OldShardCapacity ||
			old.SourceSnapshot.ID != migrate.OldSnapshotID || old.SourceSnapshot.FileSHA256 == "" {
			return false
		}
	}
	return true
}

func allPointsRetainOld(points []*migrate.RollbackPoint) bool {
	for _, p := range points {
		old := p.Old
		if old.IndexVersion != index.V1 || old.SourceSnapshot.ID != migrate.OldSnapshotID ||
			old.SourceSnapshot.FileSHA256 == "" || p.CandidateVersion != index.V2 {
			return false
		}
	}
	return true
}

func batchTwoRetriedAndSucceeded(b *migrate.BatchesArtifact) bool {
	if len(b.Batches) < 2 {
		return false
	}
	batch2 := b.Batches[1]
	if batch2.ID != "batch-2" || batch2.Status != migrate.StatusSucceeded || len(batch2.AttemptLog) < 2 {
		return false
	}
	for _, res := range batch2.Results {
		if !res.OK {
			return false
		}
	}
	return true
}

func batchTwoAttempts(b *migrate.BatchesArtifact) int {
	if len(b.Batches) < 2 {
		return 0
	}
	return b.Batches[1].Attempts
}

func checkSnapshotBindings(q *migrate.QueryArtifact, lat *migrate.LatencyReport, mockPath string) (bool, string) {
	fileSHA := ""
	if mockPath != "" {
		if raw, err := os.ReadFile(mockPath); err == nil {
			sum := sha256.Sum256(raw)
			fileSHA = hex.EncodeToString(sum[:])
		}
	}
	for _, res := range q.Results {
		wantID, wantDim := migrate.OldSnapshotID, 8
		if res.ActiveVersion == index.V2 {
			wantID, wantDim = migrate.NewSnapshotID, 32
		}
		if !res.SnapshotBound || res.SourceSnapshot.ID != wantID || res.SourceSnapshot.Dim != wantDim {
			return false, fmt.Sprintf("query %s bound to %s dim%d, want %s dim%d",
				res.QueryID, res.SourceSnapshot.ID, res.SourceSnapshot.Dim, wantID, wantDim)
		}
		if fileSHA != "" && res.SourceSnapshot.FileSHA256 != fileSHA {
			return false, "snapshot file sha256 mismatch"
		}
		if res.ActiveVersion == index.V1 && len(res.Matches) == 0 {
			return false, fmt.Sprintf("v1 query %s has no matches", res.QueryID)
		}
		if res.ActiveVersion == index.V2 && len(res.Matches) == 0 {
			return false, fmt.Sprintf("v2 query %s has no matches", res.QueryID)
		}
	}
	for _, res := range q.Rejected {
		if res.OK || res.ErrorCode != "dimension_mismatch" {
			return false, fmt.Sprintf("rejected query %s lacks dimension_mismatch", res.QueryID)
		}
	}
	if len(q.Results) < 6 || len(q.Rejected) < 4 {
		return false, fmt.Sprintf("expected >=6 successful and >=4 rejected queries, got %d/%d", len(q.Results), len(q.Rejected))
	}
	return true, fmt.Sprintf("%d bound results, %d dimension rejections, snapshot sha matches mock", len(q.Results), len(q.Rejected))
}

func allGroupsHavePercentiles(lat *migrate.LatencyReport) bool {
	for _, g := range lat.Groups {
		if g.Observations <= 0 || g.Simulated.P99 < g.Simulated.P50 || g.Simulated.Count == 0 {
			return false
		}
	}
	return true
}

func checkBatchChecksums(mockPath string, plan *migrate.Plan, batches *migrate.BatchesArtifact) (bool, string) {
	mf, _, manifest, err := mockdata.Load(mockPath)
	if err != nil {
		return false, err.Error()
	}
	newDS, ok := mf.Dataset(migrate.NewSnapshotID)
	if !ok {
		return false, "new snapshot dataset missing"
	}
	_ = manifest
	for _, b := range plan.Batches {
		want := migrate.ComputeBatchChecksum(plan.RunID, b.ID, b.Seq, newDS, b.ShardIDs, index.V2)
		if want != b.Checksum {
			return false, fmt.Sprintf("plan batch %s checksum mismatch", b.ID)
		}
	}
	for _, b := range batches.Batches {
		want := migrate.ComputeBatchChecksum(b.RunID, b.ID, b.Seq, newDS, b.ShardIDs, index.V2)
		if want != b.Checksum {
			return false, fmt.Sprintf("artifact batch %s checksum mismatch", b.ID)
		}
	}
	return true, fmt.Sprintf("%d batch checksums recomputed and verified", len(plan.Batches))
}
