// Package pipeline orchestrates mock generation, dual-policy evaluation,
// retention and snapshot persistence for one run.
package pipeline

import (
	"fmt"
	"math/rand/v2"
	"time"

	"riskguard/internal/eval"
	"riskguard/internal/mock"
	"riskguard/internal/policy"
	"riskguard/internal/snapshot"
	"riskguard/internal/store"
)

// Config controls a pipeline run.
type Config struct {
	Seed             int64
	VariantsPerGroup int
	IncludeAdversary bool
	SnapshotDir      string
}

// VersionRun bundles one policy version's artifacts.
type VersionRun struct {
	Version      policy.Version `json:"version"`
	BatchID      string         `json:"batchId"`
	Evaluation   eval.Result    `json:"evaluation"`
	SnapshotPath string         `json:"snapshotPath"`
}

// VersionDrift describes a group whose conclusion changes between versions.
type VersionDrift struct {
	GroupID     string          `json:"groupId"`
	RiskType    policy.RiskType `json:"riskType"`
	V1Decisions map[string]int  `json:"v1Decisions"`
	V2Decisions map[string]int  `json:"v2Decisions"`
}

// Report is the end-to-end result of one run.
type Report struct {
	RunID        string         `json:"runId"`
	StartedAt    string         `json:"startedAt"`
	RequestCount int            `json:"requestCount"`
	Versions     []VersionRun   `json:"versions"`
	VersionDrift []VersionDrift `json:"versionDrift"`
}

// Runner executes pipelines against a shared retention store.
type Runner struct {
	store *store.Store
	now   func() time.Time
}

// NewRunner builds a runner.
func NewRunner(archive *store.Store) *Runner {
	return &Runner{store: archive, now: time.Now}
}

// Run generates inputs, evaluates them under every policy version, retains
// records and writes one JSON snapshot per version batch.
func (r *Runner) Run(cfg Config) (Report, error) {
	started := r.now().UTC()
	rng := rand.New(rand.NewPCG(uint64(cfg.Seed), uint64(cfg.Seed+1)))
	requests := mock.Generate(rng, cfg.VariantsPerGroup)
	if cfg.IncludeAdversary {
		requests = append(requests, mock.RenderAdversarial()...)
	}

	runID := started.Format("20060102T150405")
	report := Report{
		RunID:        runID,
		StartedAt:    started.Format(time.RFC3339),
		RequestCount: len(requests),
		Versions:     make([]VersionRun, 0, 2),
		VersionDrift: []VersionDrift{},
	}

	var groupReportsByVersion []map[string]eval.GroupReport
	for _, version := range []policy.Version{policy.V1, policy.V2} {
		engine := policy.NewEngine(version)
		records := make([]policy.Record, 0, len(requests))
		for _, request := range requests {
			records = append(records, engine.Evaluate(request))
		}

		batchID := fmt.Sprintf("%s-%s", runID, version)
		r.store.Append(batchID, version, started.Format(time.RFC3339), records)
		evaluation := eval.Evaluate(batchID, version, records)

		batch, err := r.store.Get(batchID)
		if err != nil {
			return Report{}, err
		}
		snapshotFile := snapshot.Build(batch, r.now())
		path, err := snapshot.Write(cfg.SnapshotDir, snapshotFile)
		if err != nil {
			return Report{}, err
		}

		report.Versions = append(report.Versions, VersionRun{
			Version: version, BatchID: batchID,
			Evaluation: evaluation, SnapshotPath: path,
		})
		groupReportsByVersion = append(groupReportsByVersion, indexReports(evaluation.GroupReports))
	}

	report.VersionDrift = compareVersions(groupReportsByVersion[0], groupReportsByVersion[1])
	return report, nil
}

func indexReports(reports []eval.GroupReport) map[string]eval.GroupReport {
	out := make(map[string]eval.GroupReport, len(reports))
	for _, report := range reports {
		out[report.GroupID] = report
	}
	return out
}

func compareVersions(v1, v2 map[string]eval.GroupReport) []VersionDrift {
	var drifts []VersionDrift
	for groupID, reportV1 := range v1 {
		reportV2, ok := v2[groupID]
		if !ok || sameDecisionCounts(reportV1.Decisions, reportV2.Decisions) {
			continue
		}
		drifts = append(drifts, VersionDrift{
			GroupID:     groupID,
			RiskType:    reportV1.RiskType,
			V1Decisions: reportV1.Decisions,
			V2Decisions: reportV2.Decisions,
		})
	}
	return drifts
}

func sameDecisionCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for decision, count := range a {
		if b[decision] != count {
			return false
		}
	}
	return true
}
