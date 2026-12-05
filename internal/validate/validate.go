// Package validate verifies design-draft references (component/version
// existence, local asset presence and SHA-256 checksums) and version
// snapshots (evidence resolution and digest seals) before JSON snapshots are
// written.
package validate

import (
	"fmt"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/digestx"
	"designspec/internal/domain"
)

// Severity levels.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Issue is one validation finding.
type Issue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
}

// Check is a single verified condition.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// DraftRefResult is the per-reference validation outcome.
type DraftRefResult struct {
	DraftID     string  `json:"draft_id"`
	DraftTitle  string  `json:"draft_title"`
	RefID       string  `json:"ref_id"`
	ComponentID string  `json:"component_id"`
	Version     string  `json:"version"`
	AssetPath   string  `json:"asset_path"`
	Role        string  `json:"role,omitempty"`
	Status      string  `json:"status"` // valid | warning | invalid
	AssetSHA256 string  `json:"asset_sha256,omitempty"`
	Checks      []Check `json:"checks"`
	Issues      []Issue `json:"issues"`
}

// DraftReport aggregates draft reference validation.
type DraftReport struct {
	TotalReferences int              `json:"total_references"`
	Valid           int              `json:"valid"`
	WithWarnings    int              `json:"with_warnings"`
	Invalid         int              `json:"invalid"`
	Results         []DraftRefResult `json:"results"`
}

// SnapshotResult is the per-version-snapshot validation outcome.
type SnapshotResult struct {
	SnapshotID     string  `json:"snapshot_id"`
	ComponentID    string  `json:"component_id"`
	Version        string  `json:"version"`
	Status         string  `json:"status"`
	RuleDigest     string  `json:"rule_digest"`
	ComputedDigest string  `json:"computed_rule_digest,omitempty"`
	SnapshotDigest string  `json:"snapshot_digest"`
	ComputedSeal   string  `json:"computed_snapshot_digest,omitempty"`
	Checks         []Check `json:"checks"`
	Issues         []Issue `json:"issues"`
}

// SnapshotReport aggregates version snapshot validation.
type SnapshotReport struct {
	Total   int              `json:"total"`
	Valid   int              `json:"valid"`
	Invalid int              `json:"invalid"`
	Results []SnapshotResult `json:"results"`
}

// Report is the full validation output consumed by the snapshot builder.
type Report struct {
	AsOf             string         `json:"as_of"`
	Drafts           DraftReport    `json:"drafts"`
	VersionSnapshots SnapshotReport `json:"version_snapshots"`
}

// Validator holds the corpus and the as-of date used for freshness warnings.
type Validator struct {
	Dataset *domain.Dataset
	AsOf    time.Time
}

// New creates a Validator.
func New(d *domain.Dataset, asOf time.Time) *Validator { return &Validator{Dataset: d, AsOf: asOf} }

// Run validates all draft references and version snapshots.
func (v *Validator) Run() *Report {
	return &Report{
		AsOf:             v.AsOf.Format(domain.DateLayout),
		Drafts:           v.validateDrafts(),
		VersionSnapshots: v.validateSnapshots(),
	}
}

func (v *Validator) componentExists(id string) bool {
	for _, c := range v.Dataset.Components {
		if c.ComponentID == id {
			return true
		}
	}
	return false
}

func (v *Validator) evidenceForVersion(componentID, version string) []domain.Evidence {
	var out []domain.Evidence
	for _, e := range v.Dataset.Evidence {
		if e.ComponentID == componentID && e.Version == version {
			out = append(out, e)
		}
	}
	return out
}

// versionExpiredAt reports whether the component version's rules are expired
// at the validator as-of date (any record with expiry on/before as-of).
func (v *Validator) versionExpiredAt(componentID, version string) (bool, string) {
	asOf := v.AsOf
	for _, e := range v.evidenceForVersion(componentID, version) {
		if e.ExpiresAt == "" {
			continue
		}
		exp, hasExpiry, err := e.ExpiresTime()
		if err == nil && hasExpiry && !exp.After(asOf) {
			return true, e.ExpiresAt
		}
	}
	return false, ""
}

func (v *Validator) validateDrafts() DraftReport {
	rep := DraftReport{Results: []DraftRefResult{}}
	for _, draft := range v.Dataset.Drafts {
		for _, ref := range draft.References {
			rep.TotalReferences++
			r := DraftRefResult{
				DraftID: draft.DraftID, DraftTitle: draft.Title, RefID: ref.RefID,
				ComponentID: ref.ComponentID, Version: ref.Version,
				AssetPath: ref.AssetPath, Role: ref.Role,
				Checks: []Check{}, Issues: []Issue{},
			}
			v.checkDraftRef(ref, &r)
			switch r.Status {
			case "invalid":
				rep.Invalid++
			case "warning":
				rep.WithWarnings++
			default:
				rep.Valid++
				r.Status = "valid"
			}
			rep.Results = append(rep.Results, r)
		}
	}
	return rep
}

func (v *Validator) checkDraftRef(ref domain.DraftRef, r *DraftRefResult) {
	if v.componentExists(ref.ComponentID) {
		r.Checks = append(r.Checks, Check{Name: "component_registered", OK: true, Detail: ref.ComponentID})
	} else {
		r.Checks = append(r.Checks, Check{Name: "component_registered", OK: false})
		r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "unknown_component",
			Message: fmt.Sprintf("设计稿引用了未注册的组件 %q；相似组件不能替代", ref.ComponentID)})
		r.Status = "invalid"
		return
	}
	evs := v.evidenceForVersion(ref.ComponentID, ref.Version)
	if len(evs) > 0 {
		r.Checks = append(r.Checks, Check{Name: "version_released", OK: true, Detail: fmt.Sprintf("%s@%s (%d evidence)", ref.ComponentID, ref.Version, len(evs))})
	} else {
		r.Checks = append(r.Checks, Check{Name: "version_released", OK: false})
		r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "unknown_version",
			Message:  fmt.Sprintf("设计稿引用了 %s 不存在的版本 %q", ref.ComponentID, ref.Version),
			Expected: "已发布版本", Actual: ref.Version})
		r.Status = "invalid"
		return
	}

	if expired, expires := v.versionExpiredAt(ref.ComponentID, ref.Version); expired {
		r.Issues = append(r.Issues, Issue{Severity: SeverityWarning, Code: "referenced_version_expired",
			Message: fmt.Sprintf("%s@%s 已于 %s 被新版取代，旧说明失效；需升级版本并重新核对适用页面", ref.ComponentID, ref.Version, expires)})
		if r.Status != "invalid" {
			r.Status = "warning"
		}
		r.Checks = append(r.Checks, Check{Name: "version_freshness", OK: false, Detail: "expired_at " + expires})
	} else {
		r.Checks = append(r.Checks, Check{Name: "version_freshness", OK: true})
	}

	if dataset.AssetExists(ref.AssetPath) {
		raw, err := dataset.AssetBytes(ref.AssetPath)
		if err != nil {
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "asset_unreadable", Message: err.Error()})
			r.Status = "invalid"
			return
		}
		actual := digestx.SHA256Hex(raw)
		r.AssetSHA256 = actual
		r.Checks = append(r.Checks, Check{Name: "asset_present", OK: true, Detail: ref.AssetPath})
		if actual == ref.SHA256 {
			r.Checks = append(r.Checks, Check{Name: "checksum_sha256", OK: true, Detail: actual})
		} else {
			r.Checks = append(r.Checks, Check{Name: "checksum_sha256", OK: false})
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "checksum_mismatch",
				Message:  "设计稿资源校验和与引用声明不一致，文件可能被篡改或快照过期",
				Expected: ref.SHA256, Actual: actual})
			r.Status = "invalid"
		}
	} else {
		r.Checks = append(r.Checks, Check{Name: "asset_present", OK: false, Detail: ref.AssetPath})
		r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "asset_missing",
			Message: fmt.Sprintf("设计稿资源不存在: %s", ref.AssetPath)})
		r.Status = "invalid"
	}
}

func (v *Validator) validateSnapshots() SnapshotReport {
	rep := SnapshotReport{Results: []SnapshotResult{}}
	index := map[string]domain.Evidence{}
	for _, e := range v.Dataset.Evidence {
		index[e.EvidenceID] = e
	}
	for _, snap := range v.Dataset.VersionSnapshots {
		rep.Total++
		r := SnapshotResult{
			SnapshotID: snap.SnapshotID, ComponentID: snap.ComponentID, Version: snap.Version,
			RuleDigest: snap.RuleDigest, SnapshotDigest: snap.SnapshotDigest,
			Checks: []Check{}, Issues: []Issue{},
		}
		if v.componentExists(snap.ComponentID) {
			r.Checks = append(r.Checks, Check{Name: "component_registered", OK: true})
		} else {
			r.Checks = append(r.Checks, Check{Name: "component_registered", OK: false})
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "unknown_component", Message: "版本快照组件未注册"})
			r.Status = "invalid"
			rep.Invalid++
			rep.Results = append(rep.Results, r)
			continue
		}
		evs := v.evidenceForVersion(snap.ComponentID, snap.Version)
		if len(evs) == 0 {
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "unknown_version", Message: "快照版本没有任何证据"})
			r.Status = "invalid"
			rep.Invalid++
			rep.Results = append(rep.Results, r)
			continue
		}
		versionOK := true
		var referenced []domain.Evidence
		for _, id := range snap.EvidenceIDs {
			e, ok := index[id]
			if !ok || e.ComponentID != snap.ComponentID || e.Version != snap.Version {
				versionOK = false
				r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "evidence_unresolved",
					Message: fmt.Sprintf("快照引用的证据 %s 无法解析到 %s@%s", id, snap.ComponentID, snap.Version)})
				continue
			}
			if e.ReleasedAt != snap.ReleasedAt {
				r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "release_date_mismatch",
					Message: fmt.Sprintf("证据 %s 发布日期 %s 与快照 %s 不一致", id, e.ReleasedAt, snap.ReleasedAt)})
			}
			referenced = append(referenced, e)
		}
		r.Checks = append(r.Checks, Check{Name: "evidence_resolved", OK: versionOK, Detail: fmt.Sprintf("%d evidence", len(snap.EvidenceIDs))})

		computedRule := digestx.RuleDigest(referenced)
		r.ComputedDigest = computedRule
		if computedRule == snap.RuleDigest {
			r.Checks = append(r.Checks, Check{Name: "rule_digest_sha256", OK: true})
		} else {
			r.Checks = append(r.Checks, Check{Name: "rule_digest_sha256", OK: false})
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "rule_digest_mismatch",
				Message: "版本快照规则摘要与证据重算结果不一致", Expected: snap.RuleDigest, Actual: computedRule})
		}

		sealInput := snap
		sealInput.RuleDigest = computedRule
		computedSeal := digestx.SnapshotDigest(sealInput)
		r.ComputedSeal = computedSeal
		if computedSeal == snap.SnapshotDigest {
			r.Checks = append(r.Checks, Check{Name: "snapshot_seal_sha256", OK: true})
		} else {
			r.Checks = append(r.Checks, Check{Name: "snapshot_seal_sha256", OK: false})
			r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: "snapshot_digest_mismatch",
				Message: "版本快照封印校验失败", Expected: snap.SnapshotDigest, Actual: computedSeal})
		}

		invalid := false
		for _, is := range r.Issues {
			if is.Severity == SeverityError {
				invalid = true
				break
			}
		}
		if invalid {
			r.Status = "invalid"
			rep.Invalid++
		} else {
			r.Status = "valid"
			rep.Valid++
		}
		rep.Results = append(rep.Results, r)
	}
	return rep
}
