package engine

import (
	"fmt"
	"sort"

	"spreadsheetaudit/internal/formula"
	"spreadsheetaudit/internal/model"
)

type FormulaRef struct {
	Ref       string              `json:"ref"`
	Formula   string              `json:"formula,omitempty"`
	Expanded  string              `json:"expanded"`
	Value     model.Value         `json:"value"`
	Override  *model.Value        `json:"override,omitempty"`
	Source    model.SourceBinding `json:"source,omitempty"`
	Version   string              `json:"version"`
	IsFormula bool                `json:"isFormula"`
}

type CalcStep struct {
	Ref       string              `json:"ref"`
	Formula   string              `json:"formula,omitempty"`
	Expanded  string              `json:"expanded"`
	Value     model.Value         `json:"value"`
	DependsOn []string            `json:"dependsOn,omitempty"`
	Source    model.SourceBinding `json:"source,omitempty"`
	Protected bool                `json:"protectedOverride,omitempty"`
}

type QueryEval struct {
	TargetKind  string       `json:"targetKind"`
	Target      string       `json:"target"`
	Formula     string       `json:"formula,omitempty"`
	Expanded    string       `json:"expanded"`
	Answer      model.Value  `json:"answer"`
	Rows        []int        `json:"rows"`
	FormulaRefs []FormulaRef `json:"formulaRefs"`
	CalcPath    []string     `json:"calcPath"`
	Steps       []CalcStep   `json:"steps"`
}

// EvaluateTarget resolves a cell or aggregation against one immutable
// revision and returns the answer plus an expanded, replayable calculation.
func EvaluateTarget(version *model.Version, target string) (*QueryEval, error) {
	if version == nil {
		return nil, fmt.Errorf("nil version")
	}
	graph, err := BuildGraph(version.Data)
	if err != nil {
		return nil, err
	}
	ctx := EffectiveContext{Data: version.Data}
	result := &QueryEval{Target: target, FormulaRefs: []FormulaRef{}, CalcPath: []string{}, Steps: []CalcStep{}}

	if agg, ok := version.Data.Aggregations[target]; ok {
		result.TargetKind = "aggregation"
		result.Formula = agg.Formula
		defaultSheet := DefaultSheet(version.Data)
		expr, err := formula.Parse(agg.Formula, defaultSheet)
		if err != nil {
			return nil, fmt.Errorf("aggregation %q: %w", target, err)
		}
		result.Expanded = expr.Expand(ctx)
		result.Answer = expr.Eval(ctx)
		direct, err := resolveDependencies(expr.Dependencies())
		if err != nil {
			return nil, fmt.Errorf("aggregation %q: %w", target, err)
		}
		refs, order := relevantCells(graph, direct)
		result.Rows = rowsFromRefs(refs)
		result.FormulaRefs = buildFormulaRefs(version, graph, ctx, refs)
		result.CalcPath = append(order, "aggregation:"+target)
		result.Steps = buildSteps(version, graph, order)
		result.Steps = append(result.Steps, CalcStep{
			Ref: "aggregation:" + target, Formula: agg.Formula,
			Expanded: result.Expanded, Value: result.Answer, DependsOn: direct,
		})
		return result, nil
	}

	ref, err := model.ParseRef(target, "")
	if err != nil {
		return nil, fmt.Errorf("unknown query target %q", target)
	}
	key := ref.String()
	cell, ok := version.Data.Cells[key]
	if !ok {
		return nil, fmt.Errorf("cell %q is not present in version %s", key, version.ID)
	}
	result.TargetKind = "cell"
	result.Target = key
	result.Answer = cell.Effective()
	result.Rows = []int{ref.Row}
	if cell.IsFormula() {
		expr := graph.Expressions[key]
		if expr == nil {
			return nil, fmt.Errorf("cell %q has no parsed formula", key)
		}
		result.Formula = cell.Formula
		result.Expanded = expr.Expand(ctx)
		direct, err := resolveDependencies(expr.Dependencies())
		if err != nil {
			return nil, err
		}
		refs, order := relevantCells(graph, direct)
		result.Rows = mergeRows(result.Rows, rowsFromRefs(refs))
		result.FormulaRefs = buildFormulaRefs(version, graph, ctx, refs)
		result.CalcPath = append(order, key)
		result.Steps = buildSteps(version, graph, order)
		targetStep := CalcStep{
			Ref: key, Formula: cell.Formula, Expanded: expr.Expand(ctx),
			Value: result.Answer, DependsOn: direct,
			Source: cell.Source, Protected: cell.HasOverride(),
		}
		if cell.HasOverride() {
			automatic := expr.Eval(ctx)
			targetStep.Expanded += " ; automatic=" + formula.FormatValue(automatic)
		}
		result.Steps = append(result.Steps, targetStep)
	} else {
		result.Expanded = formula.FormatValue(result.Answer)
		result.CalcPath = []string{key}
		result.Steps = []CalcStep{{
			Ref: key, Expanded: result.Expanded, Value: result.Answer,
			Source: cell.Source,
		}}
	}
	return result, nil
}

func relevantCells(graph *Graph, direct []string) ([]string, []string) {
	set := make(map[string]bool)
	var visit func(string)
	visit = func(ref string) {
		for _, dep := range graph.Deps[ref] {
			if set[dep] {
				continue
			}
			set[dep] = true
			visit(dep)
		}
	}
	for _, ref := range direct {
		set[ref] = true
		visit(ref)
	}
	var refs []string
	for ref := range set {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	var order []string
	for _, ref := range graph.Order {
		if set[ref] {
			order = append(order, ref)
		}
	}
	return refs, order
}

func buildFormulaRefs(version *model.Version, graph *Graph, ctx formula.Context, refs []string) []FormulaRef {
	out := make([]FormulaRef, 0, len(refs))
	for _, ref := range refs {
		cell, ok := version.Data.Cells[ref]
		entry := FormulaRef{Ref: ref, Version: version.ID, Value: model.Blank()}
		if ok {
			entry.Value = cell.Effective()
			entry.Source = cell.Source
			entry.Override = cell.Override
			entry.Formula = cell.Formula
			entry.IsFormula = cell.IsFormula()
			if expr := graph.Expressions[ref]; expr != nil {
				entry.Expanded = expr.Expand(ctx)
			} else {
				entry.Expanded = formula.FormatValue(entry.Value)
			}
		} else {
			entry.Expanded = "BLANK (cell absent from snapshot)"
		}
		out = append(out, entry)
	}
	return out
}

func buildSteps(version *model.Version, graph *Graph, order []string) []CalcStep {
	ctx := EffectiveContext{Data: version.Data}
	steps := make([]CalcStep, 0, len(order))
	for _, ref := range order {
		cell := version.Data.Cells[ref]
		expr := graph.Expressions[ref]
		if expr == nil {
			continue
		}
		step := CalcStep{
			Ref: ref, Formula: cell.Formula, Expanded: expr.Expand(ctx),
			Value: cell.Effective(), DependsOn: graph.Deps[ref],
			Source: cell.Source, Protected: cell.HasOverride(),
		}
		if cell.HasOverride() {
			auto := expr.Eval(ctx)
			step.Expanded += " ; automatic=" + formula.FormatValue(auto)
		}
		steps = append(steps, step)
	}
	return steps
}

func rowsFromRefs(refs []string) []int {
	var rows []int
	for _, ref := range refs {
		parsed, err := model.ParseRef(ref, "")
		if err == nil {
			rows = append(rows, parsed.Row)
		}
	}
	return uniqueInts(rows)
}

func mergeRows(a, b []int) []int {
	return uniqueInts(append(append([]int(nil), a...), b...))
}

func uniqueInts(in []int) []int {
	set := make(map[int]bool)
	var out []int
	for _, n := range in {
		if set[n] {
			continue
		}
		set[n] = true
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}
