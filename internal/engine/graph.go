package engine

import (
	"fmt"
	"sort"
	"strings"

	"spreadsheetaudit/internal/formula"
	"spreadsheetaudit/internal/model"
)

const maxRangeCells = 200000

// Graph is the dependency graph for one workbook revision.
type Graph struct {
	Data        model.Data
	Deps        map[string][]string
	RevDeps     map[string][]string
	Expressions map[string]formula.Expr
	Order       []string
}

// BuildGraph parses every formula, resolves ranges, and produces a stable
// topological order. Cycles and oversized ranges are rejected.
func BuildGraph(data model.Data) (*Graph, error) {
	g := &Graph{
		Data:        data,
		Deps:        make(map[string][]string),
		RevDeps:     make(map[string][]string),
		Expressions: make(map[string]formula.Expr),
	}
	for ref, cell := range data.Cells {
		if !cell.IsFormula() {
			continue
		}
		addr, err := model.ParseRef(ref, "")
		if err != nil {
			return nil, fmt.Errorf("cell %q: %w", ref, err)
		}
		expr, err := formula.Parse(cell.Formula, addr.Sheet)
		if err != nil {
			return nil, fmt.Errorf("cell %q: %w", ref, err)
		}
		g.Expressions[ref] = expr
		deps, err := resolveDependencies(expr.Dependencies())
		if err != nil {
			return nil, fmt.Errorf("cell %q: %w", ref, err)
		}
		g.Deps[ref] = deps
		for _, dep := range deps {
			g.RevDeps[dep] = append(g.RevDeps[dep], ref)
		}
	}
	for ref := range g.RevDeps {
		sort.Strings(g.RevDeps[ref])
	}
	order, err := g.topologicalOrder()
	if err != nil {
		return nil, err
	}
	g.Order = order
	return g, nil
}

func resolveDependencies(deps []formula.Dependency) ([]string, error) {
	set := make(map[string]bool)
	var out []string
	for _, dep := range deps {
		var refs []string
		if dep.Ref != nil {
			refs = []string{dep.Ref.String()}
		} else if dep.Range != nil {
			enumerated, err := EnumerateRange(*dep.Range)
			if err != nil {
				return nil, err
			}
			for _, r := range enumerated {
				refs = append(refs, r.String())
			}
		}
		for _, ref := range refs {
			if set[ref] {
				continue
			}
			set[ref] = true
			out = append(out, ref)
		}
	}
	return out, nil
}

func EnumerateRange(rng model.Range) ([]model.Ref, error) {
	n := rng.Normalized()
	if n.Sheet == "" {
		return nil, fmt.Errorf("range %s has no sheet", n.String())
	}
	rows := n.End.Row - n.Start.Row + 1
	cols := n.End.Col - n.Start.Col + 1
	if rows <= 0 || cols <= 0 {
		return nil, fmt.Errorf("range %s is empty", n.String())
	}
	if rows*cols > maxRangeCells {
		return nil, fmt.Errorf("range %s contains %d cells; limit is %d", n.String(), rows*cols, maxRangeCells)
	}
	out := make([]model.Ref, 0, rows*cols)
	for row := n.Start.Row; row <= n.End.Row; row++ {
		for col := n.Start.Col; col <= n.End.Col; col++ {
			out = append(out, model.Ref{Sheet: n.Sheet, Row: row, Col: col})
		}
	}
	return out, nil
}

func (g *Graph) topologicalOrder() ([]string, error) {
	nodes := make(map[string]bool, len(g.Expressions))
	for ref := range g.Expressions {
		nodes[ref] = true
	}
	indegree := make(map[string]int, len(nodes))
	for ref := range nodes {
		indegree[ref] = 0
	}
	for dependent, deps := range g.Deps {
		if !nodes[dependent] {
			continue
		}
		for _, dep := range deps {
			if nodes[dep] {
				indegree[dependent]++
			}
		}
	}
	var ready []string
	for ref, degree := range indegree {
		if degree == 0 {
			ready = append(ready, ref)
		}
	}
	sort.Strings(ready)
	var order []string
	for len(ready) > 0 {
		ref := ready[0]
		ready = ready[1:]
		order = append(order, ref)
		for _, dependent := range g.RevDeps[ref] {
			if !nodes[dependent] {
				continue
			}
			indegree[dependent]--
			if indegree[dependent] == 0 {
				ready = append(ready, dependent)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(nodes) {
		var cyclic []string
		for ref, degree := range indegree {
			if degree > 0 {
				cyclic = append(cyclic, ref)
			}
		}
		sort.Strings(cyclic)
		return nil, fmt.Errorf("formula dependency cycle involving: %s", strings.Join(cyclic, ", "))
	}
	return order, nil
}

// Closure returns the reverse-dependency closure of seed refs.
func (g *Graph) Closure(seeds []string) map[string]bool {
	out := make(map[string]bool)
	queue := append([]string(nil), seeds...)
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if out[ref] {
			continue
		}
		out[ref] = true
		queue = append(queue, g.RevDeps[ref]...)
	}
	return out
}

// PathTo returns dependency cells and formula order needed to evaluate target.
func (g *Graph) PathTo(target string) ([]string, []string) {
	cellDeps := make(map[string]bool)
	var walk func(string)
	walk = func(ref string) {
		for _, dep := range g.Deps[ref] {
			if cellDeps[dep] {
				continue
			}
			cellDeps[dep] = true
			walk(dep)
		}
	}
	walk(target)
	include := make(map[string]bool)
	if _, ok := g.Expressions[target]; ok {
		include[target] = true
	}
	for ref := range cellDeps {
		if _, ok := g.Expressions[ref]; ok {
			include[ref] = true
		}
	}
	var order []string
	for _, ref := range g.Order {
		if include[ref] {
			order = append(order, ref)
		}
	}
	var refs []string
	for ref := range cellDeps {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	return refs, order
}

// EffectiveContext reads effective values from a revision.
type EffectiveContext struct {
	Data model.Data
}

func (c EffectiveContext) Cell(ref model.Ref) model.Value {
	cell, ok := c.Data.Cells[ref.String()]
	if !ok {
		return model.Blank()
	}
	return cell.Effective()
}

func (c EffectiveContext) RangeRefs(rng model.Range) []model.Ref {
	refs, _ := EnumerateRange(rng)
	return refs
}

func CellRef(cell model.Cell) (model.Ref, error) {
	return model.ParseRef(cell.Ref, "")
}

func DefaultSheet(data model.Data) string {
	sheets := make(map[string]bool)
	for _, cell := range data.Cells {
		ref, err := CellRef(cell)
		if err == nil {
			sheets[ref.Sheet] = true
		}
	}
	if len(sheets) != 1 {
		return ""
	}
	for sheet := range sheets {
		return sheet
	}
	return ""
}
