package formula

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"spreadsheetaudit/internal/model"
)

// Context supplies effective cell values for a single workbook revision.
type Context interface {
	Cell(ref model.Ref) model.Value
	RangeRefs(rng model.Range) []model.Ref
}

type Dependency struct {
	Ref   *model.Ref
	Range *model.Range
}

// Expr is the parsed formula tree.
type Expr interface {
	Eval(Context) model.Value
	Expand(Context) string
	Formula() string
	Dependencies() []Dependency
}

type numberExpr struct{ n float64 }

func (e *numberExpr) Eval(Context) model.Value { return model.Number(e.n) }
func (e *numberExpr) Expand(Context) string    { return strconv.FormatFloat(e.n, 'f', -1, 64) }
func (e *numberExpr) Formula() string          { return e.Expand(nil) }
func (e *numberExpr) Dependencies() []Dependency {
	return nil
}

type stringExpr struct{ s string }

func (e *stringExpr) Eval(Context) model.Value { return model.Text(e.s) }
func (e *stringExpr) Expand(Context) string    { return strconv.Quote(e.s) }
func (e *stringExpr) Formula() string          { return e.Expand(nil) }
func (e *stringExpr) Dependencies() []Dependency {
	return nil
}

type boolExpr struct{ b bool }

func (e *boolExpr) Eval(Context) model.Value { return model.Bool(e.b) }
func (e *boolExpr) Expand(Context) string    { return strings.ToUpper(strconv.FormatBool(e.b)) }
func (e *boolExpr) Formula() string          { return e.Expand(nil) }
func (e *boolExpr) Dependencies() []Dependency {
	return nil
}

type refExpr struct{ ref model.Ref }

func (e *refExpr) Eval(ctx Context) model.Value {
	if ctx == nil {
		return model.Blank()
	}
	return ctx.Cell(e.ref)
}

func (e *refExpr) Expand(ctx Context) string {
	v := e.Eval(ctx)
	return e.ref.String() + "=" + FormatValue(v)
}

func (e *refExpr) Formula() string { return e.ref.String() }
func (e *refExpr) Dependencies() []Dependency {
	ref := e.ref
	return []Dependency{{Ref: &ref}}
}

type rangeExpr struct{ rng model.Range }

func (e *rangeExpr) Eval(ctx Context) model.Value {
	return model.Errorf("#VALUE! range %s requires an aggregate", e.rng.String())
}

func (e *rangeExpr) Expand(ctx Context) string {
	var parts []string
	if ctx != nil {
		for _, ref := range ctx.RangeRefs(e.rng) {
			parts = append(parts, ref.A1()+"="+FormatValue(ctx.Cell(ref)))
		}
	}
	return e.rng.String() + "=[" + strings.Join(parts, ", ") + "]"
}

func (e *rangeExpr) Formula() string { return e.rng.String() }
func (e *rangeExpr) Dependencies() []Dependency {
	rng := e.rng
	return []Dependency{{Range: &rng}}
}

type unaryExpr struct {
	op string
	x  Expr
}

func (e *unaryExpr) Eval(ctx Context) model.Value {
	v := e.x.Eval(ctx)
	if v.IsError() {
		return v
	}
	n, ok := v.AsNumber()
	if !ok {
		return model.Errorf("#VALUE!")
	}
	switch e.op {
	case "+":
		return model.Number(n)
	case "-":
		return model.Number(-n)
	case "%":
		return model.Number(n / 100)
	default:
		return model.Errorf("#NAME? operator %s", e.op)
	}
}

func (e *unaryExpr) Expand(ctx Context) string { return e.op + "(" + e.x.Expand(ctx) + ")" }
func (e *unaryExpr) Formula() string           { return e.op + e.x.Formula() }
func (e *unaryExpr) Dependencies() []Dependency {
	return e.x.Dependencies()
}

type binaryExpr struct {
	op          string
	left, right Expr
}

func (e *binaryExpr) Eval(ctx Context) model.Value {
	l := e.left.Eval(ctx)
	if l.IsError() {
		return l
	}
	r := e.right.Eval(ctx)
	if r.IsError() {
		return r
	}
	if e.op == "&" {
		return model.Text(l.String() + r.String())
	}
	if isComparison(e.op) {
		return model.Bool(compareValues(l, r, e.op))
	}
	ln, lok := l.AsNumber()
	rn, rok := r.AsNumber()
	if !lok || !rok {
		return model.Errorf("#VALUE!")
	}
	switch e.op {
	case "+":
		return model.Number(ln + rn)
	case "-":
		return model.Number(ln - rn)
	case "*":
		return model.Number(ln * rn)
	case "/":
		if rn == 0 {
			return model.Errorf("#DIV/0!")
		}
		return model.Number(ln / rn)
	case "^":
		return model.Number(math.Pow(ln, rn))
	default:
		return model.Errorf("#NAME? operator %s", e.op)
	}
}

func (e *binaryExpr) Expand(ctx Context) string {
	return "(" + e.left.Expand(ctx) + " " + e.op + " " + e.right.Expand(ctx) + ")"
}

func (e *binaryExpr) Formula() string {
	return "(" + e.left.Formula() + " " + e.op + " " + e.right.Formula() + ")"
}

func (e *binaryExpr) Dependencies() []Dependency {
	return append(e.left.Dependencies(), e.right.Dependencies()...)
}

type funcExpr struct {
	name string
	args []Expr
}

func (e *funcExpr) Expand(ctx Context) string {
	parts := make([]string, len(e.args))
	for i, arg := range e.args {
		parts[i] = arg.Expand(ctx)
	}
	return e.name + "(" + strings.Join(parts, ", ") + ")"
}

func (e *funcExpr) Formula() string {
	parts := make([]string, len(e.args))
	for i, arg := range e.args {
		parts[i] = arg.Formula()
	}
	return e.name + "(" + strings.Join(parts, ", ") + ")"
}

func (e *funcExpr) Dependencies() []Dependency {
	var out []Dependency
	for _, arg := range e.args {
		out = append(out, arg.Dependencies()...)
	}
	return out
}

func (e *funcExpr) Eval(ctx Context) model.Value {
	return evalFunction(e.name, e.args, ctx)
}

func isComparison(op string) bool {
	switch op {
	case "=", "<>", "!=", "<", ">", "<=", ">=":
		return true
	}
	return false
}

func compareValues(a, b model.Value, op string) bool {
	an, aok := a.AsNumber()
	bn, bok := b.AsNumber()
	var cmp int
	if aok && bok && a.Kind != model.KindText && b.Kind != model.KindText {
		switch {
		case an < bn:
			cmp = -1
		case an > bn:
			cmp = 1
		}
	} else {
		as, bs := a.String(), b.String()
		cmp = strings.Compare(as, bs)
	}
	switch op {
	case "=":
		return cmp == 0
	case "<>", "!=":
		return cmp != 0
	case "<":
		return cmp < 0
	case ">":
		return cmp > 0
	case "<=":
		return cmp <= 0
	case ">=":
		return cmp >= 0
	}
	return false
}

// FormatValue renders a value inside expanded formulas and traces.
func FormatValue(v model.Value) string {
	switch v.Kind {
	case model.KindText:
		return strconv.Quote(v.Text)
	case model.KindBlank, "":
		return "BLANK"
	case model.KindBool:
		return strings.ToUpper(strconv.FormatBool(v.Bool))
	case model.KindError:
		return v.Error
	default:
		return v.String()
	}
}

func (e *funcExpr) String() string { return e.Formula() }

func expectNumber(v model.Value) (float64, *model.Value) {
	if v.IsError() {
		return 0, &v
	}
	n, ok := v.AsNumber()
	if !ok {
		ev := model.Errorf("#VALUE!")
		return 0, &ev
	}
	return n, nil
}

func invalidArg(name string) model.Value {
	return model.Errorf("#VALUE! %s received an invalid argument", name)
}

func validateArity(name string, args []Expr, min, max int) model.Value {
	if len(args) < min || max > 0 && len(args) > max {
		if max <= 0 {
			return model.Errorf("#VALUE! %s expects at least %d arguments", name, min)
		}
		return model.Errorf("#VALUE! %s expects %d..%d arguments", name, min, max)
	}
	return model.Blank()
}

func parseError(format string, args ...any) error {
	return fmt.Errorf("formula: "+format, args...)
}
