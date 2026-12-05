// Package pipeline orchestrates the end-to-end design-spec retrieval run:
// fixed traceable scenarios, mobile/desktop comparison, reference and
// snapshot validation, version-switch page recheck, invariant checks and
// JSON artifact/snapshot writing. The CLI and HTTP server share it.
package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"designspec/internal/domain"
	"designspec/internal/recheck"
	"designspec/internal/retrieve"
	"designspec/internal/snapshotbuild"
	"designspec/internal/trace"
	"designspec/internal/validate"
)

// SwitchPair describes the version-switch recheck scenario.
type SwitchPair struct {
	ComponentID string
	FromVersion string
	ToVersion   string
}

// Options controls a pipeline run.
type Options struct {
	AsOf        time.Time
	GeneratedAt time.Time
	ArtifactDir string // empty => build documents in memory only
	Switch      SwitchPair
	WriteTrace  bool
}

// ScenarioSuite is the retrieval report document.
type ScenarioSuite struct {
	Schema      string                         `json:"schema"`
	GeneratedAt string                         `json:"generated_at"`
	AsOf        string                         `json:"as_of"`
	Scenarios   []snapshotbuild.ScenarioOutput `json:"scenarios"`
}

// Output is everything a run produced.
type Output struct {
	Suite         *ScenarioSuite
	Validation    *validate.Report
	Recheck       *recheck.Report
	PlatformDiffs []*retrieve.PlatformDiff
	Document      *snapshotbuild.Document
	Artifacts     []snapshotbuild.ArtifactFile
	TracePath     string
	SnapshotRec   snapshotbuild.ArtifactFile
	SidecarPath   string
}

// DefaultSwitch is the headline component revision in the mock corpus.
var DefaultSwitch = SwitchPair{ComponentID: "button", FromVersion: "1.4.0", ToVersion: "2.0.0"}

// Run executes the pipeline against the supplied dataset.
func Run(ds *domain.Dataset, opts Options) (*Output, error) {
	if opts.AsOf.IsZero() {
		opts.AsOf = time.Now()
	}
	opts.AsOf = time.Date(opts.AsOf.Year(), opts.AsOf.Month(), opts.AsOf.Day(), 0, 0, 0, 0, opts.AsOf.Location())
	if opts.GeneratedAt.IsZero() {
		opts.GeneratedAt = time.Now()
	}
	if opts.Switch.ComponentID == "" {
		opts.Switch = DefaultSwitch
	}

	svc := retrieve.NewService(ds)
	root := trace.New("pipeline-" + opts.AsOf.Format("20060102"))
	var traceFile *os.File
	if opts.ArtifactDir != "" && opts.WriteTrace {
		if err := os.MkdirAll(opts.ArtifactDir, 0o755); err != nil {
			return nil, err
		}
		tracePath := filepath.Join(opts.ArtifactDir, "trace.jsonl")
		f, err := os.Create(tracePath)
		if err != nil {
			return nil, err
		}
		traceFile = f
		defer f.Close()
		root.WithJSONL(f)
	}

	root.Add("pipeline", "start", 0, map[string]any{
		"as_of": opts.AsOf.Format(domain.DateLayout), "artifact_dir": opts.ArtifactDir,
	})

	scenarios := buildScenarios(opts.AsOf)
	suite := &ScenarioSuite{
		Schema:      "designspec/retrieval-report/v1",
		GeneratedAt: opts.GeneratedAt.Format(time.RFC3339),
		AsOf:        opts.AsOf.Format(domain.DateLayout),
		Scenarios:   []snapshotbuild.ScenarioOutput{},
	}
	for _, sc := range scenarios {
		tr := trace.New("retrieve-" + sc.Name)
		if traceFile != nil {
			tr.WithJSONL(traceFile)
		}
		res, err := svc.Retrieve(sc.Query, tr)
		if err != nil {
			return nil, fmt.Errorf("scenario %s: %w", sc.Name, err)
		}
		suite.Scenarios = append(suite.Scenarios, snapshotbuild.ScenarioOutput{
			Name: sc.Name, Description: sc.Description, Result: res,
		})
	}
	root.Add("retrieval", "scenarios_completed", len(suite.Scenarios), nil)

	platformDiffs := []*retrieve.PlatformDiff{}
	for _, id := range []string{"button", "icon-button"} {
		pd, err := svc.PlatformDiff(id, "")
		if err != nil {
			return nil, err
		}
		platformDiffs = append(platformDiffs, pd)
	}
	root.Add("platform_diff", "mobile_desktop_compared", len(platformDiffs), nil)

	validator := validate.New(ds, opts.AsOf)
	validation := validator.Run()
	root.Add("validation", "drafts_and_snapshots_validated",
		validation.Drafts.TotalReferences+validation.VersionSnapshots.Total,
		map[string]any{
			"draft_invalid":    validation.Drafts.Invalid,
			"snapshot_invalid": validation.VersionSnapshots.Invalid,
		})

	rc, err := recheck.Build(ds, svc, opts.Switch.ComponentID, opts.Switch.FromVersion, opts.Switch.ToVersion, opts.AsOf)
	if err != nil {
		return nil, err
	}
	root.Add("recheck", "version_switch_pages_analyzed", rc.Summary.PagesWithBinding, map[string]any{
		"recheck_required": rc.Summary.RecheckRequired,
		"check_items":      rc.Summary.TotalCheckItems,
	})

	out := &Output{Suite: suite, Validation: validation, Recheck: rc, PlatformDiffs: platformDiffs}

	if err := checkInvariants(suite, validation, rc); err != nil {
		return nil, fmt.Errorf("pipeline invariant failed: %w", err)
	}
	root.Add("invariants", "guarantees_verified", 4, map[string]any{"ok": true})

	var artifacts []snapshotbuild.ArtifactFile
	if opts.ArtifactDir != "" {
		retPath := filepath.Join(opts.ArtifactDir, "retrieval", "retrieval-report.json")
		rec, err := snapshotbuild.WriteJSON(retPath, suite)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, rec)

		valPath := filepath.Join(opts.ArtifactDir, "validation", "validation-report.json")
		rec, err = snapshotbuild.WriteJSON(valPath, validation)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, rec)

		rcPath := filepath.Join(opts.ArtifactDir, "recheck", "version-switch-recheck.json")
		rec, err = snapshotbuild.WriteJSON(rcPath, rc)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, rec)
		out.Artifacts = artifacts
	}

	doc, err := snapshotbuild.Build(ds, snapshotbuild.BuildOptions{
		AsOf: opts.AsOf, GeneratedAt: opts.GeneratedAt,
		Scenarios: suite.Scenarios, PlatformDiffs: platformDiffs,
		Validation: validation, Recheck: rc, ArtifactFiles: artifacts,
	})
	if err != nil {
		return nil, err
	}
	out.Document = doc

	if opts.ArtifactDir != "" {
		snapRec, sidecar, err := snapshotbuild.WriteSnapshot(opts.ArtifactDir, doc)
		if err != nil {
			return nil, err
		}
		out.SnapshotRec = snapRec
		out.SidecarPath = sidecar
		out.Artifacts = append(out.Artifacts, snapRec)
		if traceFile != nil {
			out.TracePath = filepath.Join(opts.ArtifactDir, "trace.jsonl")
		}
		root.Add("persist", "json_snapshot_written", 1, map[string]any{
			"path": snapRec.Path, "sha256": snapRec.SHA256, "sidecar": sidecar,
		})
	}
	root.Add("pipeline", "finish", 0, nil)
	return out, nil
}

type scenarioSpec struct {
	Name        string
	Description string
	Query       retrieve.Query
}

func buildScenarios(asOf time.Time) []scenarioSpec {
	historical := time.Date(2025, 10, 1, 0, 0, 0, 0, asOf.Location())
	future := time.Date(2027, 7, 1, 0, 0, 0, 0, asOf.Location())
	return []scenarioSpec{
		{
			Name:        "button-current-all-scopes",
			Description: "按钮组件按精确标识 + 发布日期检索：2.0.0 摘录为当前有效，1.0.0/1.4.0 旧说明进入失效项。",
			Query:       retrieve.Query{ComponentID: "button", AsOf: asOf, TraceID: "scn-button-all"},
		},
		{
			Name:        "button-mobile-differences",
			Description: "本地 mock 的移动端按钮规则：48dp 触控区、12dp 圆角等移动差异。",
			Query:       retrieve.Query{ComponentID: "button", AsOf: asOf, Platform: domain.PlatformMobile, TraceID: "scn-button-mobile"},
		},
		{
			Name:        "button-desktop-differences",
			Description: "本地 mock 的桌面端按钮规则：36px 高度、8px 圆角等桌面差异。",
			Query:       retrieve.Query{ComponentID: "button", AsOf: asOf, Platform: domain.PlatformDesktop, TraceID: "scn-button-desktop"},
		},
		{
			Name:        "icon-button-similar-isolation",
			Description: "相似组件图标按钮独立检索：不得自动共用按钮规则，结果只含 icon-button 证据。",
			Query:       retrieve.Query{ComponentID: "icon-button", AsOf: asOf, TraceID: "scn-icon-button"},
		},
		{
			Name:        "button-historical-as-of",
			Description: "回溯到 2025-10-01：1.4.0 为当前版本，1.0.0 已失效，2.0.0 尚未发布被日期过滤。",
			Query:       retrieve.Query{ComponentID: "button", AsOf: historical, TraceID: "scn-button-history"},
		},
		{
			Name:        "button-future-release-cutoff",
			Description: "切换到 2027-07-01 时点：2.1.0 预览版已到发布日期，可被检索到。",
			Query:       retrieve.Query{ComponentID: "button", AsOf: future, TraceID: "scn-button-future"},
		},
	}
}

func checkInvariants(suite *ScenarioSuite, val *validate.Report, rc *recheck.Report) error {
	byName := map[string]*snapshotbuild.ScenarioOutput{}
	for i := range suite.Scenarios {
		byName[suite.Scenarios[i].Name] = &suite.Scenarios[i]
	}
	icon := byName["icon-button-similar-isolation"]
	if icon == nil || icon.Result == nil {
		return fmt.Errorf("missing icon-button isolation scenario")
	}
	for _, item := range append(append([]retrieve.Item{}, icon.Result.Excerpts...), icon.Result.ExpiredItems...) {
		if item.ComponentID != "icon-button" {
			return fmt.Errorf("similar-component leakage: icon-button result contains %s", item.ComponentID)
		}
	}

	btn := byName["button-current-all-scopes"]
	if btn == nil || btn.Result == nil {
		return fmt.Errorf("missing button scenario")
	}
	hasCurrent200 := false
	hasExpired140 := false
	for _, it := range btn.Result.Excerpts {
		if it.Version == "2.0.0" {
			hasCurrent200 = true
		}
	}
	for _, it := range btn.Result.ExpiredItems {
		if it.EvidenceID == "EV-BTN-1401" {
			hasExpired140 = true
		}
	}
	if !hasCurrent200 || !hasExpired140 {
		return fmt.Errorf("expiration chain not reflected (current200=%v expired1401=%v)", hasCurrent200, hasExpired140)
	}

	codes := map[string]int{}
	for _, r := range val.Drafts.Results {
		for _, is := range r.Issues {
			codes[is.Code]++
		}
	}
	for _, r := range val.VersionSnapshots.Results {
		for _, is := range r.Issues {
			codes[is.Code]++
		}
	}
	for _, want := range []string{"unknown_version", "checksum_mismatch", "asset_missing", "rule_digest_mismatch"} {
		if codes[want] == 0 {
			return fmt.Errorf("validation fixture did not exercise %s", want)
		}
	}

	pageIDs := map[string]recheck.PageRecheck{}
	for _, p := range rc.Pages {
		pageIDs[p.PageID] = p
	}
	checkoutM, okM := pageIDs["page-checkout-mobile"]
	checkoutD, okD := pageIDs["page-checkout-desktop"]
	if !okM || checkoutM.Status != "recheck_required" || len(checkoutM.RecheckItems) == 0 {
		return fmt.Errorf("mobile checkout page not flagged for recheck")
	}
	if !okD || checkoutD.Status != "recheck_required" || len(checkoutD.RecheckItems) == 0 {
		return fmt.Errorf("desktop checkout page not flagged for recheck")
	}
	if _, leaked := pageIDs["page-profile"]; leaked {
		return fmt.Errorf("page bound only to similar icon-button was pulled into button recheck")
	}
	settings := pageIDs["page-settings"]
	if settings.Status != "already_on_target" {
		return fmt.Errorf("page already on target should be already_on_target, got %q", settings.Status)
	}
	return nil
}

// MustJSON is a helper for tests/handlers that marshal pipeline output.
func MustJSON(v any) []byte {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return raw
}

// ArtifactDirFor returns the default artifacts directory relative to the
// working directory (repo root when run via scripts/demo.sh).
func ArtifactDirFor(explicit string) string {
	if explicit != "" {
		return explicit
	}
	return filepath.Join("artifacts")
}
