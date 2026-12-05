package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// SourceBinding ties a source cell back to one imported document revision.
type SourceBinding struct {
	SourceID string `json:"sourceId,omitempty"`
	Locator  string `json:"locator,omitempty"`
}

// Cell is both an input cell and a formula cell. An Override wins over
// Formula and Value when the effective cell value is requested.
type Cell struct {
	Ref       string        `json:"ref"`
	Formula   string        `json:"formula,omitempty"`
	Value     Value         `json:"value"`
	Override  *Value        `json:"override,omitempty"`
	Source    SourceBinding `json:"source,omitempty"`
	UpdatedIn string        `json:"updatedIn,omitempty"`
}

func (c Cell) IsFormula() bool   { return c.Formula != "" }
func (c Cell) HasOverride() bool { return c.Override != nil }

func (c Cell) Effective() Value {
	if c.Override != nil {
		return *c.Override
	}
	return c.Value
}

// Aggregation is a named summary expression. It is versioned with the cell
// data so the displayed summary can never silently use another revision.
type Aggregation struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Formula     string `json:"formula"`
	Description string `json:"description,omitempty"`
}

// Source describes an imported table revision.
type Source struct {
	ID       string    `json:"id"`
	URI      string    `json:"uri"`
	Revision string    `json:"revision"`
	Checksum string    `json:"checksum"`
	Imported time.Time `json:"imported,omitempty"`
}

// Data is an immutable-by-convention workbook revision.
type Data struct {
	Cells        map[string]Cell        `json:"cells"`
	Aggregations map[string]Aggregation `json:"aggregations,omitempty"`
}

func NewData() Data {
	return Data{
		Cells:        make(map[string]Cell),
		Aggregations: make(map[string]Aggregation),
	}
}

func (d Data) Clone() Data {
	out := Data{
		Cells:        make(map[string]Cell, len(d.Cells)),
		Aggregations: make(map[string]Aggregation, len(d.Aggregations)),
	}
	for k, c := range d.Cells {
		if c.Override != nil {
			override := *c.Override
			c.Override = &override
		}
		out.Cells[k] = c
	}
	for k, a := range d.Aggregations {
		out.Aggregations[k] = a
	}
	return out
}

// Version is an immutable snapshot identified by a content hash.
type Version struct {
	ID           string    `json:"id"`
	WorkbookID   string    `json:"workbookId"`
	Sequence     int       `json:"sequence"`
	ParentID     string    `json:"parentId,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	Reason       string    `json:"reason,omitempty"`
	Data         Data      `json:"data"`
	Sources      []Source  `json:"sources"`
	SnapshotHash string    `json:"snapshotHash"`
}

func (v *Version) EnsureHash() string {
	if v.SnapshotHash == "" {
		v.SnapshotHash = SnapshotHash(v.Data, v.Sources)
	}
	return v.SnapshotHash
}

func (v *Version) Clone() *Version {
	out := *v
	out.Data = v.Data.Clone()
	out.Sources = append([]Source(nil), v.Sources...)
	return &out
}

func SnapshotHash(data Data, sources []Source) string {
	cells := data.Cells
	if cells == nil {
		cells = map[string]Cell{}
	}
	aggregations := data.Aggregations
	if aggregations == nil {
		aggregations = map[string]Aggregation{}
	}
	if sources == nil {
		sources = []Source{}
	}
	payload := struct {
		Cells        map[string]Cell        `json:"cells"`
		Aggregations map[string]Aggregation `json:"aggregations"`
		Sources      []Source               `json:"sources"`
	}{
		Cells:        cells,
		Aggregations: aggregations,
		Sources:      sources,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Workbook owns all revisions. CurrentVersion is the only mutable pointer.
type Workbook struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Current   string              `json:"currentVersion"`
	Versions  map[string]*Version `json:"versions"`
	CreatedAt time.Time           `json:"createdAt"`
}

type CellChange struct {
	Ref          string   `json:"ref"`
	Change       string   `json:"change"`
	Fields       []string `json:"fields,omitempty"`
	Old          *Cell    `json:"old,omitempty"`
	New          *Cell    `json:"new,omitempty"`
	OldEffective *Value   `json:"oldEffective,omitempty"`
	NewEffective *Value   `json:"newEffective,omitempty"`
	OldFormula   string   `json:"oldFormula,omitempty"`
	NewFormula   string   `json:"newFormula,omitempty"`
}

type AggregationChange struct {
	ID     string       `json:"id"`
	Change string       `json:"change"`
	Old    *Aggregation `json:"old,omitempty"`
	New    *Aggregation `json:"new,omitempty"`
}

// VersionDiff is the archived explanation of what changed between revisions.
type VersionDiff struct {
	FromVersion  string              `json:"fromVersion,omitempty"`
	ToVersion    string              `json:"toVersion"`
	Cells        []CellChange        `json:"cells"`
	Aggregations []AggregationChange `json:"aggregations,omitempty"`
}

func DiffData(from, to *Version) VersionDiff {
	diff := VersionDiff{ToVersion: to.ID, Cells: []CellChange{}}
	if from != nil {
		diff.FromVersion = from.ID
	}
	for ref, newCell := range to.Data.Cells {
		var oldCell Cell
		ok := false
		if from != nil {
			oldCell, ok = from.Data.Cells[ref]
		}
		if !ok {
			n := newCell
			eff := n.Effective()
			diff.Cells = append(diff.Cells, CellChange{
				Ref: ref, Change: "added", New: &n, NewEffective: &eff,
				NewFormula: n.Formula,
			})
			continue
		}
		fields := changedFields(oldCell, newCell)
		if len(fields) == 0 {
			continue
		}
		o, n := oldCell, newCell
		oldEff, newEff := o.Effective(), n.Effective()
		diff.Cells = append(diff.Cells, CellChange{
			Ref: ref, Change: "modified", Fields: fields,
			Old: &o, New: &n,
			OldEffective: &oldEff, NewEffective: &newEff,
			OldFormula: o.Formula, NewFormula: n.Formula,
		})
	}
	if from != nil {
		for ref, oldCell := range from.Data.Cells {
			if _, ok := to.Data.Cells[ref]; ok {
				continue
			}
			o := oldCell
			eff := o.Effective()
			diff.Cells = append(diff.Cells, CellChange{
				Ref: ref, Change: "removed", Old: &o, OldEffective: &eff,
				OldFormula: o.Formula,
			})
		}
	}
	sort.Slice(diff.Cells, func(i, j int) bool { return diff.Cells[i].Ref < diff.Cells[j].Ref })

	var fromAgg map[string]Aggregation
	if from != nil {
		fromAgg = from.Data.Aggregations
	}
	for id, newAgg := range to.Data.Aggregations {
		if from == nil {
			diff.Aggregations = append(diff.Aggregations, AggregationChange{ID: id, Change: "added", New: &newAgg})
			continue
		}
		oldAgg, ok := fromAgg[id]
		if !ok {
			diff.Aggregations = append(diff.Aggregations, AggregationChange{ID: id, Change: "added", New: &newAgg})
		} else if !aggregationsEqual(oldAgg, newAgg) {
			o, n := oldAgg, newAgg
			diff.Aggregations = append(diff.Aggregations, AggregationChange{ID: id, Change: "modified", Old: &o, New: &n})
		}
	}
	if from != nil {
		for id, oldAgg := range fromAgg {
			if _, ok := to.Data.Aggregations[id]; !ok {
				o := oldAgg
				diff.Aggregations = append(diff.Aggregations, AggregationChange{ID: id, Change: "removed", Old: &o})
			}
		}
	}
	sort.Slice(diff.Aggregations, func(i, j int) bool { return diff.Aggregations[i].ID < diff.Aggregations[j].ID })
	return diff
}

func changedFields(a, b Cell) []string {
	var fields []string
	if a.Formula != b.Formula {
		fields = append(fields, "formula")
	}
	if !a.Value.Equal(b.Value) {
		fields = append(fields, "value")
	}
	if !overridesEqual(a.Override, b.Override) {
		fields = append(fields, "override")
	}
	if a.Source != b.Source {
		fields = append(fields, "source")
	}
	return fields
}

func overridesEqual(a, b *Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func aggregationsEqual(a, b Aggregation) bool {
	return a.ID == b.ID && a.Label == b.Label && a.Formula == b.Formula && a.Description == b.Description
}

func (d VersionDiff) FormulaChanges() []CellChange {
	var out []CellChange
	for _, c := range d.Cells {
		if c.OldFormula != c.NewFormula {
			out = append(out, c)
		}
	}
	return out
}

func (d VersionDiff) IsEmpty() bool {
	return len(d.Cells) == 0 && len(d.Aggregations) == 0
}

func (v *Version) SourceByID() map[string]Source {
	out := make(map[string]Source, len(v.Sources))
	for _, s := range v.Sources {
		out[s.ID] = s
	}
	return out
}

func ValidateSources(sources []Source) error {
	seen := make(map[string]bool, len(sources))
	for _, s := range sources {
		if s.ID == "" || s.URI == "" || s.Revision == "" || s.Checksum == "" {
			return fmt.Errorf("source %q must have id, uri, revision, and checksum", s.ID)
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate source id %q", s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}
