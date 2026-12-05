package replan

import (
	"fmt"
	"sort"
	"strings"
)

// ChangeType classifies a per-step version difference.
type ChangeType string

const (
	ChangeAdded     ChangeType = "added"
	ChangeRemoved   ChangeType = "removed"
	ChangeChanged   ChangeType = "changed"
	ChangeUnchanged ChangeType = "unchanged"
)

// FieldChange is one field-level difference between two step versions.
type FieldChange struct {
	Field string `json:"field"`
	Old   string `json:"old,omitempty"`
	New   string `json:"new,omitempty"`
}

// Change is the deduplicated unit of a plan version comparison.
type Change struct {
	Key          string        `json:"key"`
	FromVersion  string        `json:"from_version"`
	ToVersion    string        `json:"to_version"`
	StepID       string        `json:"step_id"`
	Type         ChangeType    `json:"type"`
	Title        string        `json:"title,omitempty"`
	Fields       []FieldChange `json:"fields,omitempty"`
	OldDependsOn []string      `json:"old_depends_on,omitempty"`
	NewDependsOn []string      `json:"new_depends_on,omitempty"`
}

// DedupKey identifies a change across repeated snapshots.
func (c Change) DedupKey() string {
	return c.FromVersion + "|" + c.ToVersion + "|" + c.StepID + "|" + string(c.Type)
}

// Edge is a dependency edge: Dependent depends on Dependency.
type Edge struct {
	Dependent  string `json:"dependent"`
	Dependency string `json:"dependency"`
}

func (e Edge) Key() string { return e.Dependent + "->" + e.Dependency }

// DependencyEdges returns all dependency edges of a plan, sorted.
func DependencyEdges(p *Plan) []Edge {
	var edges []Edge
	for _, s := range p.Steps {
		for _, dep := range s.DependsOn {
			edges = append(edges, Edge{Dependent: s.ID, Dependency: dep})
		}
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].Key() < edges[j].Key() })
	return edges
}

// sameSet reports whether two string slices contain the same elements.
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ca := append([]string(nil), a...)
	cb := append([]string(nil), b...)
	sort.Strings(ca)
	sort.Strings(cb)
	for i := range ca {
		if ca[i] != cb[i] {
			return false
		}
	}
	return true
}

func sortedArgs(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

// stepFieldDiff compares the execution-relevant fields of two same-id steps.
func stepFieldDiff(old, neu Step) []FieldChange {
	var diffs []FieldChange
	add := func(field, ov, nv string) {
		if ov != nv {
			diffs = append(diffs, FieldChange{Field: field, Old: ov, New: nv})
		}
	}
	add("kind", string(old.Kind), string(neu.Kind))
	add("tool", old.Tool, neu.Tool)
	add("scope", old.Scope, neu.Scope)
	add("level", string(old.Level), string(neu.Level))
	if !sameSet(old.Targets, neu.Targets) {
		diffs = append(diffs, FieldChange{"targets", strings.Join(old.Targets, ","), strings.Join(neu.Targets, ",")})
	}
	if !sameSet(old.Provides, neu.Provides) {
		diffs = append(diffs, FieldChange{"provides", strings.Join(old.Provides, ","), strings.Join(neu.Provides, ",")})
	}
	if !sameSet(old.DependsOn, neu.DependsOn) {
		diffs = append(diffs, FieldChange{"depends_on", strings.Join(old.DependsOn, ","), strings.Join(neu.DependsOn, ",")})
	}
	oa, na := strings.Join(sortedArgs(old.Args), ";"), strings.Join(sortedArgs(neu.Args), ";")
	if oa != na {
		diffs = append(diffs, FieldChange{"args", oa, na})
	}
	return diffs
}

// DiffPlans compares two plan versions by stable step id and returns the
// change set. Unchanged steps are reported as ChangeUnchanged entries so the
// caller can prove which completed reads were preserved.
func DiffPlans(oldPlan, newPlan *Plan) []Change {
	oldByID := map[string]Step{}
	for _, s := range oldPlan.Steps {
		oldByID[s.ID] = s
	}
	newByID := map[string]Step{}
	for _, s := range newPlan.Steps {
		newByID[s.ID] = s
	}
	var changes []Change
	for _, os := range oldPlan.Steps {
		base := Change{FromVersion: oldPlan.Version, ToVersion: newPlan.Version, StepID: os.ID, Title: os.Title, OldDependsOn: append([]string(nil), os.DependsOn...)}
		ns, ok := newByID[os.ID]
		if !ok {
			base.Type = ChangeRemoved
			base.Key = base.DedupKey()
			changes = append(changes, base)
			continue
		}
		base.NewDependsOn = append([]string(nil), ns.DependsOn...)
		if fields := stepFieldDiff(os, ns); len(fields) > 0 {
			base.Type = ChangeChanged
			base.Fields = fields
		} else {
			base.Type = ChangeUnchanged
		}
		base.Key = base.DedupKey()
		changes = append(changes, base)
	}
	for _, ns := range newPlan.Steps {
		if _, ok := oldByID[ns.ID]; ok {
			continue
		}
		c := Change{
			Key:         (&Change{FromVersion: oldPlan.Version, ToVersion: newPlan.Version, StepID: ns.ID, Type: ChangeAdded}).DedupKey(),
			FromVersion: oldPlan.Version, ToVersion: newPlan.Version, StepID: ns.ID,
			Type: ChangeAdded, Title: ns.Title, NewDependsOn: append([]string(nil), ns.DependsOn...),
		}
		changes = append(changes, c)
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].StepID != changes[j].StepID {
			return changes[i].StepID < changes[j].StepID
		}
		return changes[i].Type < changes[j].Type
	})
	return changes
}

// DirectlyAffected returns the ids of steps added, removed or changed.
func DirectlyAffected(changes []Change) map[string]bool {
	out := map[string]bool{}
	for _, c := range changes {
		if c.Type == ChangeAdded || c.Type == ChangeRemoved || c.Type == ChangeChanged {
			out[c.StepID] = true
		}
	}
	return out
}

// AffectedClosure expands direct changes through the OLD dependency graph:
// every downstream step that (transitively) depends on an affected step is
// also affected because its inputs may have changed.
func AffectedClosure(changes []Change, oldPlan *Plan) map[string]bool {
	direct := DirectlyAffected(changes)
	reverse := map[string][]string{} // dependency -> dependents
	for _, s := range oldPlan.Steps {
		for _, dep := range s.DependsOn {
			reverse[dep] = append(reverse[dep], s.ID)
		}
	}
	out := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		if out[id] {
			return
		}
		out[id] = true
		for _, d := range reverse[id] {
			walk(d)
		}
	}
	for id := range direct {
		walk(id)
	}
	return out
}

// ValidatePlan checks stable unique ids and an acyclic dependency graph with
// references that all exist.
func ValidatePlan(p *Plan) error {
	if p == nil {
		return fmt.Errorf("计划为空")
	}
	if strings.TrimSpace(p.Version) == "" {
		return fmt.Errorf("计划版本 version 必填")
	}
	ids := map[string]bool{}
	byID := map[string]Step{}
	for _, s := range p.Steps {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("存在缺少 id 的步骤")
		}
		if ids[s.ID] {
			return fmt.Errorf("步骤 id 重复: %s", s.ID)
		}
		ids[s.ID] = true
		byID[s.ID] = s
		if s.Kind != StepRead && s.Kind != StepWrite {
			return fmt.Errorf("步骤 %s 的 kind 必须是 read 或 write", s.ID)
		}
		if strings.TrimSpace(s.Scope) == "" {
			return fmt.Errorf("步骤 %s 缺少 scope", s.ID)
		}
	}
	for _, s := range p.Steps {
		for _, dep := range s.DependsOn {
			if dep == s.ID {
				return fmt.Errorf("步骤 %s 不能依赖自身", s.ID)
			}
			if !ids[dep] {
				return fmt.Errorf("步骤 %s 依赖不存在的步骤 %s", s.ID, dep)
			}
		}
	}
	if _, err := TopoOrder(p.Steps); err != nil {
		return err
	}
	return nil
}

// TopoOrder returns step ids in dependency order (dependencies first).
func TopoOrder(steps []Step) ([]string, error) {
	byID := map[string]Step{}
	indeg := map[string]int{}
	for _, s := range steps {
		byID[s.ID] = s
		indeg[s.ID] = 0
	}
	for _, s := range steps {
		for _, dep := range s.DependsOn {
			if _, ok := byID[dep]; !ok {
				return nil, fmt.Errorf("步骤 %s 依赖不存在的步骤 %s", s.ID, dep)
			}
			indeg[s.ID]++
		}
	}
	var queue []string
	for _, s := range steps {
		if indeg[s.ID] == 0 {
			queue = append(queue, s.ID)
		}
	}
	sort.Strings(queue)
	var order []string
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		// 谁依赖 id
		var dependents []string
		for _, s := range steps {
			for _, dep := range s.DependsOn {
				if dep == id {
					dependents = append(dependents, s.ID)
				}
			}
		}
		sort.Strings(dependents)
		for _, d := range dependents {
			indeg[d]--
			if indeg[d] == 0 {
				queue = append(queue, d)
				sort.Strings(queue)
			}
		}
	}
	if len(order) != len(steps) {
		return nil, fmt.Errorf("计划依赖存在环")
	}
	return order, nil
}
