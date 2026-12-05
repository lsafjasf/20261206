package engine

import (
	"reflect"
	"testing"

	"spreadsheetaudit/internal/model"
)

func fixtureData(t *testing.T) model.Data {
	t.Helper()
	data := model.NewData()
	for ref, n := range map[string]float64{"Data!A1": 1, "Data!A2": 2, "Data!A3": 3} {
		r, err := model.ParseRef(ref, "")
		if err != nil {
			t.Fatal(err)
		}
		data.Cells[r.String()] = model.Cell{Ref: r.String(), Value: model.Number(n)}
	}
	for ref, f := range map[string]string{
		"Data!B1": "=SUM(Data!A1:A3)",
		"Data!B2": "=Data!B1*2",
		"Data!B3": "=Data!B2+Data!B1",
	} {
		r, err := model.ParseRef(ref, "")
		if err != nil {
			t.Fatal(err)
		}
		data.Cells[r.String()] = model.Cell{Ref: r.String(), Formula: f}
	}
	data.Aggregations["total"] = model.Aggregation{ID: "total", Formula: "=SUM(Data!A1:A3)+Data!B1"}
	return data
}

func TestIncrementalRecalculation(t *testing.T) {
	data := fixtureData(t)
	graph, result, err := CalculateAll(data, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if got := data.Cells["Data!B3"].Value.String(); got != "18" {
		t.Fatalf("initial B3=%s", got)
	}
	if len(result.Recalculated) != 3 {
		t.Fatalf("initial recalc=%v", result.Recalculated)
	}
	_ = graph

	value := model.Number(5)
	updated, recalc, err := ApplyEdits(data, []Edit{{Ref: "Data!A2", Value: &value}}, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.Cells["Data!B1"].Value.String(); got != "9" {
		t.Fatalf("B1=%s", got)
	}
	if got := updated.Cells["Data!B3"].Value.String(); got != "27" {
		t.Fatalf("B3=%s", got)
	}
	wantRecalc := []string{"Data!B1", "Data!B2", "Data!B3"}
	if !reflect.DeepEqual(recalc.Recalculated, wantRecalc) {
		t.Fatalf("recalc=%v want=%v", recalc.Recalculated, wantRecalc)
	}
	if updated.Cells["Data!A1"].UpdatedIn == "v2" {
		t.Fatal("unaffected source cell was touched")
	}
}

func TestOverrideProtectsCellAndPropagates(t *testing.T) {
	data := fixtureData(t)
	if _, _, err := CalculateAll(data, "v1"); err != nil {
		t.Fatal(err)
	}
	override := model.Number(100)
	updated, recalc, err := ApplyEdits(data, []Edit{{Ref: "Data!B1", Override: &override}}, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.Cells["Data!B1"].Effective().String(); got != "100" {
		t.Fatalf("override=%s", got)
	}
	if got := updated.Cells["Data!B3"].Value.String(); got != "300" {
		t.Fatalf("dependent B3=%s", got)
	}
	if len(recalc.Recalculated) != 2 {
		t.Fatalf("recalc=%v", recalc.Recalculated)
	}

	value := model.Number(9)
	updated2, recalc2, err := ApplyEdits(updated, []Edit{{Ref: "Data!A1", Value: &value}}, "v3")
	if err != nil {
		t.Fatal(err)
	}
	if got := updated2.Cells["Data!B1"].Effective().String(); got != "100" {
		t.Fatalf("override overwritten: %s", got)
	}
	if len(recalc2.Recalculated) != 0 {
		t.Fatalf("unexpected recalc=%v", recalc2.Recalculated)
	}
	if !contains(recalc2.Protected, "Data!B1") {
		t.Fatalf("protected=%v", recalc2.Protected)
	}

	cleared, recalc3, err := ApplyEdits(updated2, []Edit{{Ref: "Data!B1", ClearOverride: true}}, "v4")
	if err != nil {
		t.Fatal(err)
	}
	if got := cleared.Cells["Data!B1"].Effective().String(); got != "14" {
		t.Fatalf("cleared B1=%s", got)
	}
	if got := cleared.Cells["Data!B3"].Value.String(); got != "42" {
		t.Fatalf("cleared dependent B3=%s", got)
	}
	if !contains(recalc3.Recalculated, "Data!B1") {
		t.Fatalf("clearing did not recompute formula: %v", recalc3.Recalculated)
	}
}

func TestCycleIsRejected(t *testing.T) {
	data := model.NewData()
	ref, _ := model.ParseRef("Sheet!A1", "")
	data.Cells[ref.String()] = model.Cell{Ref: ref.String(), Formula: "=Sheet!A2"}
	ref2, _ := model.ParseRef("Sheet!A2", "")
	data.Cells[ref2.String()] = model.Cell{Ref: ref2.String(), Formula: "=Sheet!A1"}
	if _, _, err := CalculateAll(data, "v1"); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestQueryExpandsFormulaReferences(t *testing.T) {
	data := fixtureData(t)
	if _, _, err := CalculateAll(data, "v1"); err != nil {
		t.Fatal(err)
	}
	version := &model.Version{ID: "v1", Data: data}
	eval, err := EvaluateTarget(version, "total")
	if err != nil {
		t.Fatal(err)
	}
	if eval.Answer.String() != "12" {
		t.Fatalf("answer=%s", eval.Answer)
	}
	if !contains(eval.CalcPath, "Data!B1") {
		t.Fatalf("path=%v", eval.CalcPath)
	}
	if len(eval.FormulaRefs) != 4 {
		t.Fatalf("refs=%v", eval.FormulaRefs)
	}
	if len(eval.Rows) != 3 || eval.Rows[0] != 1 || eval.Rows[2] != 3 {
		t.Fatalf("rows=%v", eval.Rows)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
