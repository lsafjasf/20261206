package archive

import (
	"fmt"
	"reflect"
	"sort"
	"time"

	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/model"
)

type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type FormulaDifference struct {
	Ref            string `json:"ref"`
	OldFormula     string `json:"oldFormula"`
	NewFormula     string `json:"newFormula"`
	CurrentFormula string `json:"currentFormula"`
	Match          bool   `json:"match"`
}

type ReplayResult struct {
	QueryID          string              `json:"queryId"`
	VersionID        string              `json:"versionId"`
	SnapshotHash     string              `json:"snapshotHash"`
	ExpectedHash     string              `json:"expectedHash"`
	OK               bool                `json:"ok"`
	ExpectedAnswer   model.Value         `json:"expectedAnswer"`
	ReplayedAnswer   model.Value         `json:"replayedAnswer"`
	ExpectedRows     []int               `json:"expectedRows"`
	ReplayedRows     []int               `json:"replayedRows"`
	ExpectedExpanded string              `json:"expectedExpanded"`
	ReplayedExpanded string              `json:"replayedExpanded"`
	FormulaDiffs     []FormulaDifference `json:"formulaDiffs"`
	Provenance       []SourceCheck       `json:"provenance"`
	LeaseCheck       LeaseCheck          `json:"leaseCheck"`
	CacheMismatches  []string            `json:"cacheMismatches,omitempty"`
	Checks           []Check             `json:"checks"`
}

// Replay re-evaluates an archived query from its own snapshot. It verifies
// the snapshot hash, cached formulas, revision/formula diff, source
// provenance, and the lease evidence that was captured with the query.
func Replay(record *QueryRecord) *ReplayResult {
	if record == nil {
		return &ReplayResult{OK: false, Checks: []Check{{Name: "record", OK: false, Detail: "nil query record"}}}
	}
	result := &ReplayResult{
		QueryID: record.QueryID, VersionID: record.VersionID,
		ExpectedHash:   record.SnapshotHash,
		ExpectedAnswer: record.Answer, ExpectedRows: append([]int(nil), record.Rows...),
		ExpectedExpanded: record.Expanded, FormulaDiffs: []FormulaDifference{},
		Provenance: record.Provenance, LeaseCheck: record.LeaseCheck,
		Checks: []Check{},
	}
	add := func(name string, ok bool, detail string) {
		result.Checks = append(result.Checks, Check{Name: name, OK: ok, Detail: detail})
	}

	actualHash := model.SnapshotHash(record.Snapshot, record.Sources)
	result.SnapshotHash = actualHash
	add("snapshot-hash", actualHash == record.SnapshotHash, detailHash(actualHash, record.SnapshotHash))

	sourceChecks := VerifySources(record.Snapshot, record.Sources)
	sourceMatch := sourceChecksEqual(record.Provenance, sourceChecks)
	add("provenance", sourceMatch && SourcesOK(sourceChecks), "archived source attestations must match the snapshot")
	if !sourceMatch {
		result.Provenance = sourceChecks
	}

	at := record.LeaseCheck.ValidatedAt
	if at.IsZero() {
		at = record.CreatedAt
	}
	leaseErr := ValidateLeaseAt(record.Lease, at)
	leaseConsistent := record.LeaseCheck.LeaseID == record.Lease.ID &&
		record.LeaseCheck.WorkbookID == record.Lease.WorkbookID &&
		record.LeaseCheck.VersionID == record.Lease.VersionID &&
		record.LeaseCheck.Owner == record.Lease.Owner &&
		record.LeaseCheck.Resource == record.Lease.Resource &&
		record.LeaseCheck.ExpiresAt.Equal(record.Lease.ExpiresAt)
	leaseOK := leaseErr == nil && record.LeaseCheck.OK && leaseConsistent
	detail := ""
	if leaseErr != nil {
		detail = leaseErr.Error()
	} else if !leaseConsistent {
		detail = "archived lease evidence does not match the lease"
	} else if !record.LeaseCheck.OK {
		detail = record.LeaseCheck.Error
	}
	add("resource-lease", leaseOK, detail)
	if leaseErr != nil {
		result.LeaseCheck.OK = false
		result.LeaseCheck.Error = leaseErr.Error()
	}

	version := &model.Version{
		ID: record.VersionID, WorkbookID: record.WorkbookID,
		Sequence: record.VersionSequence, ParentID: record.ParentVersionID,
		Data: record.Snapshot, Sources: record.Sources,
		SnapshotHash: record.SnapshotHash,
	}
	var parent *model.Version
	if record.ParentSnapshot != nil {
		parentID := record.ParentVersionID
		if parentID == "" {
			parentID = "parent"
		}
		parent = &model.Version{ID: parentID, WorkbookID: record.WorkbookID, Data: *record.ParentSnapshot}
	}
	computedDiff := model.DiffData(parent, version)
	diffMatches := reflect.DeepEqual(record.Diff, computedDiff)
	formulaDiffMatches := reflect.DeepEqual(record.FormulaDiff, computedDiff.FormulaChanges())
	add("revision-diff", diffMatches, "archived cell diff must be reproducible from the snapshots")
	add("formula-diff", formulaDiffMatches, "archived formula changes must match the revision diff")
	result.FormulaDiffs = formulaDiffs(record, computedDiff)

	replayedData, mismatches, err := engine.ReplayData(record.Snapshot)
	if err != nil {
		add("formula-replay", false, err.Error())
	} else {
		add("formula-replay", len(mismatches) == 0, "formula cache mismatches: "+fmt.Sprintf("%v", mismatches))
	}
	result.CacheMismatches = mismatches

	eval, err := engine.EvaluateTarget(version, record.Target)
	if err != nil {
		add("query-replay", false, err.Error())
	} else {
		result.ReplayedAnswer = eval.Answer
		result.ReplayedRows = eval.Rows
		result.ReplayedExpanded = eval.Expanded
		add("answer", eval.Answer.Equal(record.Answer), "answer value")
		add("rows", reflect.DeepEqual(eval.Rows, record.Rows), "row numbers")
		add("formula-expansion", eval.Expanded == record.Expanded, "expanded formula")
		add("formula-refs", reflect.DeepEqual(eval.FormulaRefs, record.FormulaRefs), "expanded formula references")
		add("calc-path", reflect.DeepEqual(eval.CalcPath, record.CalcPath), "calculation path")
		add("steps", reflect.DeepEqual(eval.Steps, record.Steps), "calculation steps")
		_ = replayedData
	}

	result.OK = true
	for _, check := range result.Checks {
		if !check.OK {
			result.OK = false
			break
		}
	}
	return result
}

func formulaDiffs(record *QueryRecord, computed model.VersionDiff) []FormulaDifference {
	byRef := make(map[string]model.CellChange, len(record.FormulaDiff))
	for _, change := range record.FormulaDiff {
		byRef[change.Ref] = change
	}
	refs := make([]string, 0, len(byRef))
	for ref := range byRef {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	out := make([]FormulaDifference, 0, len(refs))
	for _, ref := range refs {
		change := byRef[ref]
		diff := FormulaDifference{
			Ref: ref, OldFormula: change.OldFormula,
			NewFormula: change.NewFormula,
		}
		if cell, ok := record.Snapshot.Cells[ref]; ok {
			diff.CurrentFormula = cell.Formula
		}
		diff.Match = diff.CurrentFormula == diff.NewFormula
		if computedCell, ok := findCellChange(computed.Cells, ref); ok {
			if computedCell.OldFormula != diff.OldFormula || computedCell.NewFormula != diff.NewFormula {
				diff.Match = false
			}
		}
		out = append(out, diff)
	}
	return out
}

func findCellChange(changes []model.CellChange, ref string) (model.CellChange, bool) {
	for _, change := range changes {
		if change.Ref == ref {
			return change, true
		}
	}
	return model.CellChange{}, false
}

func sourceChecksEqual(a, b []SourceCheck) bool {
	if len(a) != len(b) {
		return false
	}
	left := append([]SourceCheck(nil), a...)
	right := append([]SourceCheck(nil), b...)
	sort.Slice(left, func(i, j int) bool { return left[i].ID < left[j].ID })
	sort.Slice(right, func(i, j int) bool { return right[i].ID < right[j].ID })
	return reflect.DeepEqual(left, right)
}

func detailHash(actual, expected string) string {
	if actual == expected {
		return ""
	}
	return "actual=" + actual + " expected=" + expected
}

// ValidAt is useful for mocks that construct leases in the future.
func ValidAt(lease Lease, at time.Time) LeaseCheck {
	check := LeaseCheck{
		LeaseID: lease.ID, WorkbookID: lease.WorkbookID,
		VersionID: lease.VersionID, Owner: lease.Owner, Resource: lease.Resource,
		ValidatedAt: at, ExpiresAt: lease.ExpiresAt,
	}
	if err := ValidateLeaseAt(lease, at); err != nil {
		check.Error = err.Error()
	} else {
		check.OK = true
	}
	return check
}
