package engine

import (
	"fmt"
	"sort"

	"spreadsheetaudit/internal/formula"
	"spreadsheetaudit/internal/model"
)

// Edit describes a source, formula, or override mutation.
type Edit struct {
	Ref           string               `json:"ref"`
	Formula       *string              `json:"formula,omitempty"`
	Value         *model.Value         `json:"value,omitempty"`
	Source        *model.SourceBinding `json:"source,omitempty"`
	Override      *model.Value         `json:"override,omitempty"`
	ClearOverride bool                 `json:"clearOverride,omitempty"`
	Delete        bool                 `json:"delete,omitempty"`
}

type RecalcResult struct {
	Recalculated []string `json:"recalculated"`
	Protected    []string `json:"protectedOverrides"`
	Changed      []string `json:"changed"`
	Evaluated    []string `json:"evaluated,omitempty"`
}

// NormalizeData canonicalizes cell keys and validates every address.
func NormalizeData(data model.Data) (model.Data, error) {
	out := model.NewData()
	for key, cell := range data.Cells {
		refText := cell.Ref
		if refText == "" {
			refText = key
		}
		ref, err := model.ParseRef(refText, "")
		if err != nil {
			return model.Data{}, fmt.Errorf("cell %q: %w", key, err)
		}
		canonical := ref.String()
		if _, exists := out.Cells[canonical]; exists {
			return model.Data{}, fmt.Errorf("duplicate canonical cell %s", canonical)
		}
		cell.Ref = canonical
		out.Cells[canonical] = cell
	}
	for id, agg := range data.Aggregations {
		if agg.ID == "" {
			agg.ID = id
		}
		if agg.ID != id {
			return model.Data{}, fmt.Errorf("aggregation key %q does not match id %q", id, agg.ID)
		}
		out.Aggregations[id] = agg
	}
	return out, nil
}

// CalculateAll evaluates every formula in dependency order.
func CalculateAll(data model.Data, versionID string) (*Graph, RecalcResult, error) {
	graph, err := BuildGraph(data)
	if err != nil {
		return nil, RecalcResult{}, err
	}
	var recalculated, protected []string
	for _, ref := range graph.Order {
		cell := data.Cells[ref]
		if cell.HasOverride() {
			protected = append(protected, ref)
			continue
		}
		value := graph.Expressions[ref].Eval(EffectiveContext{Data: data})
		cell.Value = value
		cell.UpdatedIn = versionID
		data.Cells[ref] = cell
		recalculated = append(recalculated, ref)
	}
	changed := make([]string, 0, len(recalculated))
	for _, ref := range recalculated {
		changed = append(changed, ref)
	}
	sort.Strings(changed)
	return graph, RecalcResult{
		Recalculated: recalculated,
		Protected:    protected,
		Changed:      changed,
		Evaluated:    append([]string(nil), recalculated...),
	}, nil
}

// ApplyEdits computes only the reverse-dependency closure of edited cells.
// Formula results are propagated only while effective values keep changing.
func ApplyEdits(oldData model.Data, edits []Edit, versionID string) (model.Data, *RecalcResult, error) {
	if len(edits) == 0 {
		return oldData.Clone(), &RecalcResult{}, nil
	}
	data := oldData.Clone()
	changed := make(map[string]bool)
	edited := make(map[string]bool)
	formulaEdited := make(map[string]bool)
	var protected []string
	protectedSet := make(map[string]bool)
	protect := func(ref string) {
		if protectedSet[ref] {
			return
		}
		protectedSet[ref] = true
		protected = append(protected, ref)
	}

	for _, edit := range edits {
		ref, err := model.ParseRef(edit.Ref, "")
		if err != nil {
			return model.Data{}, nil, fmt.Errorf("edit %q: %w", edit.Ref, err)
		}
		key := ref.String()
		oldCell, existed := oldData.Cells[key]
		oldEffective := model.Blank()
		if existed {
			oldEffective = oldCell.Effective()
		}
		cell := data.Cells[key]
		if !existed {
			cell = model.Cell{Ref: key, Value: model.Blank()}
		}
		if edit.Delete {
			delete(data.Cells, key)
			edited[key] = true
			if existed && !oldEffective.Equal(model.Blank()) {
				changed[key] = true
			} else if existed && oldCell.IsFormula() && !oldCell.HasOverride() {
				changed[key] = true
			}
			continue
		}
		if edit.Formula != nil {
			cell.Formula = *edit.Formula
			formulaEdited[key] = true
			edited[key] = true
		}
		if edit.Value != nil {
			cell.Value = *edit.Value
			edited[key] = true
		}
		if edit.Source != nil {
			cell.Source = *edit.Source
			edited[key] = true
		}
		if edit.ClearOverride {
			cell.Override = nil
			edited[key] = true
		}
		if edit.Override != nil {
			override := *edit.Override
			cell.Override = &override
			edited[key] = true
		}
		cell.Ref = key
		cell.UpdatedIn = versionID
		data.Cells[key] = cell

		if cell.HasOverride() && (edit.Value != nil || edit.Formula != nil || edit.Source != nil || edit.Override != nil) {
			protect(key)
		}
		newEffective := cell.Effective()
		if !oldEffective.Equal(newEffective) {
			changed[key] = true
		}
		if cell.HasOverride() && changed[key] {
			protect(key)
		}
	}

	graph, err := BuildGraph(data)
	if err != nil {
		return model.Data{}, nil, err
	}

	seeds := make(map[string]bool)
	for ref := range edited {
		seeds[ref] = true
	}
	for ref := range changed {
		seeds[ref] = true
	}
	candidates := graph.Closure(sortKeys(seeds))

	var recalculated []string
	var evaluated []string
	for _, ref := range graph.Order {
		if !candidates[ref] {
			continue
		}
		cell := data.Cells[ref]
		if cell.HasOverride() {
			if formulaEdited[ref] || depsChanged(graph.Deps[ref], changed) {
				protect(ref)
			}
			continue
		}
		if !formulaEdited[ref] && !depsChanged(graph.Deps[ref], changed) && !changed[ref] {
			continue
		}
		oldEffective := data.Cells[ref].Effective()
		value := graph.Expressions[ref].Eval(EffectiveContext{Data: data})
		cell.Value = value
		cell.UpdatedIn = versionID
		data.Cells[ref] = cell
		recalculated = append(recalculated, ref)
		evaluated = append(evaluated, ref)
		if !oldEffective.Equal(value) {
			changed[ref] = true
		}
	}
	sort.Strings(protected)
	changedList := sortKeys(changed)
	return data, &RecalcResult{
		Recalculated: recalculated,
		Protected:    protected,
		Changed:      changedList,
		Evaluated:    evaluated,
	}, nil
}

func depsChanged(deps []string, changed map[string]bool) bool {
	for _, dep := range deps {
		if changed[dep] {
			return true
		}
	}
	return false
}

func sortKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// ReplayData re-evaluates a complete snapshot and returns any cache mismatches.
func ReplayData(snapshot model.Data) (model.Data, []string, error) {
	data := snapshot.Clone()
	graph, err := BuildGraph(data)
	if err != nil {
		return model.Data{}, nil, err
	}
	var mismatches []string
	for _, ref := range graph.Order {
		cell := data.Cells[ref]
		if cell.HasOverride() {
			continue
		}
		expected := cell.Value
		actual := graph.Expressions[ref].Eval(EffectiveContext{Data: data})
		cell.Value = actual
		cell.UpdatedIn = ""
		data.Cells[ref] = cell
		if !expected.Equal(actual) {
			mismatches = append(mismatches, ref)
		}
	}
	return data, mismatches, nil
}

// FormulaString returns a normalized formula expression for traces.
func FormulaString(expr formula.Expr) string {
	if expr == nil {
		return ""
	}
	return expr.Formula()
}
