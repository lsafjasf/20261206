package replan

import (
	"testing"
)

func TestDiffPlansDetectsAddRemoveChange(t *testing.T) {
	v1 := &Plan{Version: "v1", Steps: []Step{
		{ID: "r1", Kind: StepRead, Scope: "db:read", Targets: []string{"a"}, DependsOn: nil},
		{ID: "w1", Kind: StepWrite, Scope: "fs:write", Targets: []string{"old.txt"}, DependsOn: []string{"r1"}},
		{ID: "gone", Kind: StepRead, Scope: "fs:read", Targets: []string{"x"}},
	}}
	v2 := &Plan{Version: "v2", Steps: []Step{
		{ID: "r1", Kind: StepRead, Scope: "db:read", Targets: []string{"a"}},                                    // unchanged
		{ID: "w1", Kind: StepWrite, Scope: "fs:write", Targets: []string{"new.txt"}, DependsOn: []string{"r1"}}, // changed target
		{ID: "r2", Kind: StepRead, Scope: "fs:read", Targets: []string{"b"}},                                    // added
	}}
	changes := DiffPlans(v1, v2)
	byID := map[string]Change{}
	for _, c := range changes {
		byID[c.StepID] = c
	}
	if byID["r1"].Type != ChangeUnchanged {
		t.Errorf("r1 应未变更，得到 %s", byID["r1"].Type)
	}
	if byID["w1"].Type != ChangeChanged {
		t.Fatalf("w1 应变更，得到 %s", byID["w1"].Type)
	}
	foundTarget := false
	for _, f := range byID["w1"].Fields {
		if f.Field == "targets" && f.Old == "old.txt" && f.New == "new.txt" {
			foundTarget = true
		}
	}
	if !foundTarget {
		t.Errorf("应记录 targets 字段差异，得到 %+v", byID["w1"].Fields)
	}
	if byID["gone"].Type != ChangeRemoved {
		t.Errorf("gone 应被移除，得到 %s", byID["gone"].Type)
	}
	if byID["r2"].Type != ChangeAdded {
		t.Errorf("r2 应新增，得到 %s", byID["r2"].Type)
	}

	edges := DependencyEdges(v2)
	if len(edges) != 1 || edges[0] != (Edge{Dependent: "w1", Dependency: "r1"}) {
		t.Errorf("新依赖边异常: %+v", edges)
	}
	closure := AffectedClosure(changes, v1)
	if !closure["gone"] || !closure["w1"] {
		t.Errorf("直接受影响集合缺失: %+v", closure)
	}
	// w1 是 r1 的下游？反向图：r1 -> w1；w1 变更本身直接受影响。
	// 依赖 w1 的步骤也应被传播命中。
	v1b := &Plan{Version: "v1", Steps: append(append([]Step{}, v1.Steps...),
		Step{ID: "down", Kind: StepWrite, Scope: "db:write", DependsOn: []string{"w1"}})}
	closure2 := AffectedClosure(DiffPlans(v1b, v2), v1b)
	if !closure2["down"] {
		t.Errorf("依赖受影响写入 w1 的下游 down 应进入影响闭包: %+v", closure2)
	}
}

func TestValidatePlanRejectsCycleAndMissingDep(t *testing.T) {
	cycle := &Plan{Version: "v1", Steps: []Step{
		{ID: "a", Kind: StepRead, Scope: "r", DependsOn: []string{"b"}},
		{ID: "b", Kind: StepRead, Scope: "r", DependsOn: []string{"a"}},
	}}
	if err := ValidatePlan(cycle); err == nil {
		t.Error("环依赖应被拒绝")
	}
	missing := &Plan{Version: "v1", Steps: []Step{
		{ID: "a", Kind: StepRead, Scope: "r", DependsOn: []string{"nope"}},
	}}
	if err := ValidatePlan(missing); err == nil {
		t.Error("不存在的依赖应被拒绝")
	}
	badKind := &Plan{Version: "v1", Steps: []Step{{ID: "a", Kind: "explode", Scope: "r"}}}
	if err := ValidatePlan(badKind); err == nil {
		t.Error("非法 kind 应被拒绝")
	}
	ok := &Plan{Version: "v1", Steps: []Step{
		{ID: "a", Kind: StepRead, Scope: "r"},
		{ID: "b", Kind: StepWrite, Scope: "w", DependsOn: []string{"a"}},
	}}
	order, err := TopoOrder(ok.Steps)
	if err != nil || len(order) != 2 || order[0] != "a" {
		t.Errorf("拓扑顺序异常: %v %v", order, err)
	}
	if err := ValidatePlan(ok); err != nil {
		t.Errorf("合法计划不应报错: %v", err)
	}
}
