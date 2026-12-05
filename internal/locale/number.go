package locale

import "strings"

// groupDigits 按 groupSize 从右向左插入千位分隔符。
func groupDigits(intPart, sep string, groupSize int) string {
	if groupSize <= 0 || len(intPart) <= groupSize {
		return intPart
	}
	var chunks []string
	head := len(intPart) % groupSize
	if head > 0 {
		chunks = append(chunks, intPart[:head])
	}
	for i := head; i < len(intPart); i += groupSize {
		chunks = append(chunks, intPart[i:i+groupSize])
	}
	return strings.Join(chunks, sep)
}

func trimTrailingZeros(frac string) string {
	return strings.TrimRight(frac, "0")
}

// FormatNumber 按区域规则格式化普通数字。
func FormatNumber(raw string, rule NumberRule) (string, error) {
	d, err := parseDecimal(raw)
	if err != nil {
		return "", err
	}
	intPart, frac := d.roundTo(rule.MaxFractionDigits)
	if len(frac) < rule.MinFractionDigits {
		frac = frac + strings.Repeat("0", rule.MinFractionDigits-len(frac))
	}
	if len(frac) > rule.MinFractionDigits {
		frac = frac[:rule.MinFractionDigits] + trimTrailingZeros(frac[rule.MinFractionDigits:])
	}
	body := groupDigits(intPart, rule.GroupSeparator, rule.GroupSize)
	if frac != "" {
		body += rule.DecimalSeparator + frac
	}
	if d.neg {
		pattern := rule.NegativePattern
		if pattern == "" {
			pattern = "-{v}"
		}
		return strings.ReplaceAll(pattern, "{v}", body), nil
	}
	return body, nil
}

// FormatPercent 把原始小数值（如 0.125）按百分比规则渲染。
func FormatPercent(raw string, rule NumberRule) (string, error) {
	d, err := parseDecimal(raw)
	if err != nil {
		return "", err
	}
	scaled := d.scalePercent()
	intPart, frac := scaled.roundTo(rule.MaxFractionDigits)
	if len(frac) < rule.MinFractionDigits {
		frac = frac + strings.Repeat("0", rule.MinFractionDigits-len(frac))
	}
	if len(frac) > rule.MinFractionDigits {
		frac = frac[:rule.MinFractionDigits] + trimTrailingZeros(frac[rule.MinFractionDigits:])
	}
	body := groupDigits(intPart, rule.GroupSeparator, rule.GroupSize)
	if frac != "" {
		body += rule.DecimalSeparator + frac
	}
	pattern := rule.PercentPattern
	if pattern == "" {
		pattern = "{v}%"
	}
	out := strings.ReplaceAll(pattern, "{v}", body)
	return strings.ReplaceAll(out, "{s}", rule.PercentSymbol), nil
}

// FormatCurrency 按货币规则渲染金额，小数位固定为货币精度。
func FormatCurrency(raw string, rule CurrencyRule) (string, error) {
	d, err := parseDecimal(raw)
	if err != nil {
		return "", err
	}
	intPart, frac := d.roundTo(rule.FractionDigits)
	if len(frac) < rule.FractionDigits {
		frac = frac + strings.Repeat("0", rule.FractionDigits-len(frac))
	}
	body := groupDigits(intPart, rule.GroupSeparator, rule.GroupSize)
	if frac != "" {
		body += rule.DecimalSeparator + frac
	}
	pattern := rule.Pattern
	if pattern == "" {
		pattern = "{s}{v}"
	}
	out := strings.ReplaceAll(pattern, "{v}", body)
	out = strings.ReplaceAll(out, "{s}", rule.Symbol)
	if d.neg {
		out = "-" + out
	}
	return out, nil
}
