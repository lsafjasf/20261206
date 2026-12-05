package formula

import (
	"math"
	"strconv"
	"strings"

	"spreadsheetaudit/internal/model"
)

func evalFunction(name string, args []Expr, ctx Context) model.Value {
	switch name {
	case "SUM":
		return evalAggregate(name, args, ctx, aggSum)
	case "AVERAGE", "AVG":
		return evalAggregate(name, args, ctx, aggAverage)
	case "MIN":
		return evalAggregate(name, args, ctx, aggMin)
	case "MAX":
		return evalAggregate(name, args, ctx, aggMax)
	case "PRODUCT":
		return evalAggregate(name, args, ctx, aggProduct)
	case "COUNT":
		values, err := collectValues(args, ctx)
		if err != nil {
			return *err
		}
		n := 0
		for _, v := range values {
			if _, ok := v.AsNumber(); ok && !v.IsBlank() && v.Kind != model.KindText {
				n++
			}
		}
		return model.Number(float64(n))
	case "COUNTA":
		values, err := collectValues(args, ctx)
		if err != nil {
			return *err
		}
		n := 0
		for _, v := range values {
			if !v.IsBlank() {
				n++
			}
		}
		return model.Number(float64(n))
	case "IF":
		if err := checkArity(name, args, 2, 3); err.IsError() {
			return err
		}
		cond := args[0].Eval(ctx)
		if cond.IsError() {
			return cond
		}
		if truthy(cond) {
			return args[1].Eval(ctx)
		}
		if len(args) == 3 {
			return args[2].Eval(ctx)
		}
		return model.Bool(false)
	case "IFERROR":
		if err := checkArity(name, args, 2, 2); err.IsError() {
			return err
		}
		v := args[0].Eval(ctx)
		if v.IsError() {
			return args[1].Eval(ctx)
		}
		return v
	case "AND", "OR":
		return evalLogical(name, args, ctx)
	case "NOT":
		if err := checkArity(name, args, 1, 1); err.IsError() {
			return err
		}
		v := args[0].Eval(ctx)
		if v.IsError() {
			return v
		}
		return model.Bool(!truthy(v))
	case "ABS", "INT":
		if err := checkArity(name, args, 1, 1); err.IsError() {
			return err
		}
		n, errv := expectNumber(args[0].Eval(ctx))
		if errv != nil {
			return *errv
		}
		if name == "ABS" {
			return model.Number(math.Abs(n))
		}
		return model.Number(math.Floor(n))
	case "ROUND":
		if err := checkArity(name, args, 1, 2); err.IsError() {
			return err
		}
		n, errv := expectNumber(args[0].Eval(ctx))
		if errv != nil {
			return *errv
		}
		digits := 0.0
		if len(args) == 2 {
			d, errv := expectNumber(args[1].Eval(ctx))
			if errv != nil {
				return *errv
			}
			digits = d
		}
		shift := math.Pow(10, digits)
		return model.Number(math.Round(n*shift) / shift)
	case "LEN":
		if err := checkArity(name, args, 1, 1); err.IsError() {
			return err
		}
		v := args[0].Eval(ctx)
		if v.IsError() {
			return v
		}
		return model.Number(float64(len([]rune(v.String()))))
	case "CONCAT", "CONCATENATE":
		values, err := collectValues(args, ctx)
		if err != nil {
			return *err
		}
		var b strings.Builder
		for _, v := range values {
			b.WriteString(v.String())
		}
		return model.Text(b.String())
	case "LOWER", "UPPER", "TRIM":
		if err := checkArity(name, args, 1, 1); err.IsError() {
			return err
		}
		v := args[0].Eval(ctx)
		if v.IsError() {
			return v
		}
		s := v.String()
		switch name {
		case "LOWER":
			return model.Text(strings.ToLower(s))
		case "UPPER":
			return model.Text(strings.ToUpper(s))
		default:
			return model.Text(strings.Join(strings.Fields(s), " "))
		}
	case "SUMIF":
		return evalIf(name, args, ctx, ifSum)
	case "COUNTIF":
		return evalIf(name, args, ctx, ifCount)
	case "AVERAGEIF":
		return evalIf(name, args, ctx, ifAverage)
	default:
		return model.Errorf("#NAME? unknown function %s", name)
	}
}

func checkArity(name string, args []Expr, min, max int) model.Value {
	return validateArity(name, args, min, max)
}

func collectValues(args []Expr, ctx Context) ([]model.Value, *model.Value) {
	var values []model.Value
	for _, arg := range args {
		if rng, ok := arg.(*rangeExpr); ok {
			for _, ref := range ctx.RangeRefs(rng.rng) {
				v := ctx.Cell(ref)
				if v.IsError() {
					return nil, &v
				}
				values = append(values, v)
			}
			continue
		}
		v := arg.Eval(ctx)
		if v.IsError() {
			return nil, &v
		}
		values = append(values, v)
	}
	return values, nil
}

type aggregateFunc func([]float64) (float64, bool)

func aggSum(nums []float64) (float64, bool) {
	sum := 0.0
	for _, n := range nums {
		sum += n
	}
	return sum, true
}

func aggAverage(nums []float64) (float64, bool) {
	if len(nums) == 0 {
		return 0, false
	}
	var sum float64
	for _, n := range nums {
		sum += n
	}
	return sum / float64(len(nums)), true
}

func aggMin(nums []float64) (float64, bool) {
	if len(nums) == 0 {
		return 0, true
	}
	min := nums[0]
	for _, n := range nums[1:] {
		if n < min {
			min = n
		}
	}
	return min, true
}

func aggMax(nums []float64) (float64, bool) {
	if len(nums) == 0 {
		return 0, true
	}
	max := nums[0]
	for _, n := range nums[1:] {
		if n > max {
			max = n
		}
	}
	return max, true
}

func aggProduct(nums []float64) (float64, bool) {
	if len(nums) == 0 {
		return 0, true
	}
	out := 1.0
	for _, n := range nums {
		out *= n
	}
	return out, true
}

func evalAggregate(name string, args []Expr, ctx Context, fn aggregateFunc) model.Value {
	if len(args) == 0 {
		return model.Errorf("#VALUE! %s expects at least one argument", name)
	}
	var nums []float64
	for _, arg := range args {
		if rng, ok := arg.(*rangeExpr); ok {
			for _, ref := range ctx.RangeRefs(rng.rng) {
				v := ctx.Cell(ref)
				if v.IsError() {
					return v
				}
				if v.Kind == model.KindNumber {
					nums = append(nums, v.Number)
				}
			}
			continue
		}
		n, errv := expectNumber(arg.Eval(ctx))
		if errv != nil {
			return *errv
		}
		nums = append(nums, n)
	}
	n, ok := fn(nums)
	if !ok {
		return model.Errorf("#DIV/0!")
	}
	return model.Number(n)
}

func evalLogical(name string, args []Expr, ctx Context) model.Value {
	if len(args) == 0 {
		return model.Errorf("#VALUE! %s expects at least one argument", name)
	}
	isAnd := name == "AND"
	for _, arg := range args {
		v := arg.Eval(ctx)
		if v.IsError() {
			return v
		}
		t := truthy(v)
		if isAnd && !t {
			return model.Bool(false)
		}
		if !isAnd && t {
			return model.Bool(true)
		}
	}
	return model.Bool(isAnd)
}

func truthy(v model.Value) bool {
	switch v.Kind {
	case model.KindBool:
		return v.Bool
	case model.KindNumber:
		return v.Number != 0
	case model.KindText:
		if strings.EqualFold(v.Text, "TRUE") {
			return true
		}
		if strings.EqualFold(v.Text, "FALSE") {
			return false
		}
		return v.Text != ""
	default:
		return false
	}
}

type ifAggregate int

const (
	ifSum ifAggregate = iota
	ifCount
	ifAverage
)

func evalIf(name string, args []Expr, ctx Context, mode ifAggregate) model.Value {
	if len(args) < 2 || len(args) > 3 {
		return model.Errorf("#VALUE! %s expects 2 or 3 arguments", name)
	}
	rng, ok := args[0].(*rangeExpr)
	if !ok {
		return model.Errorf("#VALUE! %s first argument must be a range", name)
	}
	criteria := args[1].Eval(ctx)
	if criteria.IsError() {
		return criteria
	}
	check := criteriaMatcher(criteria)
	baseRefs := ctx.RangeRefs(rng.rng)
	sumRefs := baseRefs
	if len(args) == 3 {
		sr, ok := args[2].(*rangeExpr)
		if !ok {
			return model.Errorf("#VALUE! %s third argument must be a range", name)
		}
		sumRefs = ctx.RangeRefs(sr.rng)
		if len(sumRefs) != len(baseRefs) {
			return model.Errorf("#VALUE! %s ranges must have the same size", name)
		}
	}
	var nums []float64
	count := 0
	for i, ref := range baseRefs {
		if !check(ctx.Cell(ref)) {
			continue
		}
		if mode == ifCount {
			count++
			continue
		}
		v := ctx.Cell(sumRefs[i])
		if v.IsError() {
			return v
		}
		if n, ok := v.AsNumber(); ok && v.Kind != model.KindText {
			nums = append(nums, n)
		}
	}
	switch mode {
	case ifCount:
		return model.Number(float64(count))
	case ifAverage:
		if len(nums) == 0 {
			return model.Errorf("#DIV/0!")
		}
		return model.Number(aggSumMust(nums) / float64(len(nums)))
	default:
		return model.Number(aggSumMust(nums))
	}
}

func aggSumMust(nums []float64) float64 {
	var n float64
	for _, v := range nums {
		n += v
	}
	return n
}

func criteriaMatcher(criteria model.Value) func(model.Value) bool {
	raw := criteria.String()
	op := ""
	for _, candidate := range []string{">=", "<=", "<>", ">", "<", "="} {
		if strings.HasPrefix(raw, candidate) {
			op = candidate
			raw = strings.TrimSpace(raw[len(candidate):])
			break
		}
	}
	expectedNum, parseErr := strconv.ParseFloat(raw, 64)
	numeric := parseErr == nil
	return func(v model.Value) bool {
		if v.IsBlank() {
			return raw == ""
		}
		if numeric {
			n, ok := v.AsNumber()
			if !ok || v.Kind == model.KindText {
				return false
			}
			switch op {
			case ">":
				return n > expectedNum
			case ">=":
				return n >= expectedNum
			case "<":
				return n < expectedNum
			case "<=":
				return n <= expectedNum
			case "<>":
				return n != expectedNum
			default:
				return n == expectedNum
			}
		}
		match := strings.EqualFold(v.String(), raw)
		if op == "<>" {
			return !match
		}
		return match
	}
}
