package archive

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/model"
)

// Lease is the resource reservation that protected a snapshot while a query
// was executing.
type Lease struct {
	ID         string    `json:"id"`
	WorkbookID string    `json:"workbookId"`
	VersionID  string    `json:"versionId"`
	Owner      string    `json:"owner"`
	Resource   string    `json:"resource"`
	CreatedAt  time.Time `json:"createdAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

func ValidateLeaseAt(lease Lease, at time.Time) error {
	if strings.TrimSpace(lease.ID) == "" {
		return fmt.Errorf("lease id is empty")
	}
	if strings.TrimSpace(lease.WorkbookID) == "" {
		return fmt.Errorf("lease workbook id is empty")
	}
	if strings.TrimSpace(lease.VersionID) == "" {
		return fmt.Errorf("lease version is empty")
	}
	if strings.TrimSpace(lease.Owner) == "" {
		return fmt.Errorf("lease owner is empty")
	}
	if strings.TrimSpace(lease.Resource) == "" {
		return fmt.Errorf("lease resource is empty")
	}
	if lease.ExpiresAt.IsZero() {
		return fmt.Errorf("lease expiry is empty")
	}
	if at.After(lease.ExpiresAt) || at.Before(lease.CreatedAt) {
		return fmt.Errorf("lease %s is not valid at %s (valid %s..%s)", lease.ID, at.Format(time.RFC3339), lease.CreatedAt.Format(time.RFC3339), lease.ExpiresAt.Format(time.RFC3339))
	}
	return nil
}

// LeaseCheck is the immutable evidence that a lease was checked.
type LeaseCheck struct {
	LeaseID     string    `json:"leaseId,omitempty"`
	WorkbookID  string    `json:"workbookId,omitempty"`
	VersionID   string    `json:"versionId,omitempty"`
	Owner       string    `json:"owner,omitempty"`
	Resource    string    `json:"resource,omitempty"`
	ValidatedAt time.Time `json:"validatedAt,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt,omitempty"`
	OK          bool      `json:"ok"`
	Error       string    `json:"error,omitempty"`
}

// SourceCheck is the provenance attestation for one imported table.
type SourceCheck struct {
	ID       string   `json:"id"`
	URI      string   `json:"uri"`
	Revision string   `json:"revision"`
	Checksum string   `json:"checksum"`
	Cells    []string `json:"cells,omitempty"`
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
}

func VerifySources(data model.Data, sources []model.Source) []SourceCheck {
	sourceMap := make(map[string]model.Source, len(sources))
	bound := make(map[string][]string)
	for _, cell := range data.Cells {
		if cell.Source.SourceID == "" {
			continue
		}
		bound[cell.Source.SourceID] = append(bound[cell.Source.SourceID], cell.Ref)
	}
	for _, refs := range bound {
		sort.Strings(refs)
	}
	checks := make([]SourceCheck, 0, len(sources))
	seen := make(map[string]bool)
	for _, source := range sources {
		check := SourceCheck{
			ID: source.ID, URI: source.URI, Revision: source.Revision,
			Checksum: source.Checksum, Cells: bound[source.ID],
		}
		switch {
		case source.ID == "":
			check.Error = "source id is empty"
		case seen[source.ID]:
			check.Error = "duplicate source id"
		case source.URI == "":
			check.Error = "source uri is empty"
		case source.Revision == "":
			check.Error = "source revision is empty"
		case source.Checksum == "":
			check.Error = "source checksum is empty"
		default:
			check.OK = true
		}
		seen[source.ID] = true
		sourceMap[source.ID] = source
		checks = append(checks, check)
	}
	for sourceID, refs := range bound {
		if _, ok := sourceMap[sourceID]; ok {
			continue
		}
		checks = append(checks, SourceCheck{
			ID: sourceID, Cells: refs, OK: false,
			Error: "cell binding references a source missing from the snapshot",
		})
	}
	sort.Slice(checks, func(i, j int) bool { return checks[i].ID < checks[j].ID })
	return checks
}

func SourcesOK(checks []SourceCheck) bool {
	if len(checks) == 0 {
		return true
	}
	for _, check := range checks {
		if !check.OK {
			return false
		}
	}
	return true
}

// QueryRecord is the JSON archive unit. It contains the answer, rows, the
// complete data snapshot, and both the revision diff and formula diff.
type QueryRecord struct {
	QueryID         string              `json:"queryId"`
	Question        string              `json:"question"`
	WorkbookID      string              `json:"workbookId"`
	WorkbookName    string              `json:"workbookName"`
	VersionID       string              `json:"versionId"`
	VersionSequence int                 `json:"versionSequence"`
	ParentVersionID string              `json:"parentVersionId,omitempty"`
	SnapshotHash    string              `json:"snapshotHash"`
	Target          string              `json:"target"`
	TargetKind      string              `json:"targetKind"`
	Formula         string              `json:"formula,omitempty"`
	Expanded        string              `json:"expanded"`
	Answer          model.Value         `json:"answer"`
	Rows            []int               `json:"rows"`
	FormulaRefs     []engine.FormulaRef `json:"formulaRefs"`
	CalcPath        []string            `json:"calcPath"`
	Steps           []engine.CalcStep   `json:"steps"`
	Snapshot        model.Data          `json:"snapshot"`
	ParentSnapshot  *model.Data         `json:"parentSnapshot,omitempty"`
	Sources         []model.Source      `json:"sources"`
	Provenance      []SourceCheck       `json:"provenance"`
	Lease           Lease               `json:"lease"`
	LeaseCheck      LeaseCheck          `json:"leaseCheck"`
	Diff            model.VersionDiff   `json:"diff"`
	FormulaDiff     []model.CellChange  `json:"formulaDiff"`
	CreatedAt       time.Time           `json:"createdAt"`
	Replayable      bool                `json:"replayable"`
	ArchivePath     string              `json:"archivePath,omitempty"`
	ArchiveVersion  string              `json:"archiveVersion"`
}

const ArchiveVersion = "spreadsheet-query-v1"
