package formula

import (
	"testing"

	"spreadsheetaudit/internal/model"
)

type mapContext map[string]model.Value

func (m mapContext) Cell(ref model.Ref) model.Value { return m[ref.String()] }

func (m mapContext) RangeRefs(rng model.Range) []model.Ref {
	var out []model.Ref
	n := rng.Normalized()
	for row := n.Start.Row; row <= n.End.Row; row++ {
		for col := n.Start.Col; col <= n.End.Col; col++ {
			out = append(out, model.Ref{Sheet: n.Sheet, Row: row, Col: col})
		}
	}
	return out
}

func TestParseAndEvaluateDependencies(t *testing.T) {
	expr, err := Parse("=SUM(Data!D2:D4)+Calc!B1*2", "Calc")
	if err != nil {
		t.Fatal(err)
	}
	ctx := mapContext{
		"Data!D2": model.Number(1),
		"Data!D3": model.Number(2),
		"Data!D4": model.Number(3),
		"Calc!B1": model.Number(5),
		"Calc!A1": model.Number(9),
		"Calc!C1": model.Number(7),
		"Calc!C2": model.Number(8),
		"Calc!C3": model.Number(9),
		"Calc!C4": model.Number(10),
	}
	if got := expr.Eval(ctx).String(); got != "16" {
		t.Fatalf("eval=%s", got)
	}
	deps := expr.Dependencies()
	if len(deps) != 2 || deps[0].Range == nil || deps[1].Ref == nil {
		t.Fatalf("deps=%+v", deps)
	}
	t.Log(expr.Expand(ctx))
}

func TestFunctionsAndCriteria(t *testing.T) {
	ctx := mapContext{
		"Data!A1": model.Text("open"),
		"Data!A2": model.Text("closed"),
		"Data!A3": model.Text("open"),
		"Data!B1": model.Number(10),
		"Data!B2": model.Number(20),
		"Data!B3": model.Number(30),
	}
	cases := []struct {
		formula string
		want    string
	}{
		{`=SUMIF(Data!A1:A3,"open",Data!B1:B3)`, "40"},
		{`=COUNTIF(Data!A1:A3,"open")`, "2"},
		{`=AVERAGE(Data!B1:B3)`, "20"},
		{`=IF(Data!B1>5,"yes","no")`, "yes"},
		{`=COUNT(Data!B1:B3)`, "3"},
		{`=CONCAT(Data!A1,"-",Data!B2)`, "open-20"},
	}
	for _, tc := range cases {
		expr, err := Parse(tc.formula, "Data")
		if err != nil {
			t.Fatalf("%s: %v", tc.formula, err)
		}
		if got := expr.Eval(ctx).String(); got != tc.want {
			t.Fatalf("%s: got %s want %s", tc.formula, got, tc.want)
		}
	}
}
