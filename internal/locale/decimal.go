package locale

import (
	"errors"
	"strings"
)

// decimal 是无浮点的定点数表示，fraction 为小数位原始数字串。
type decimal struct {
	neg      bool
	intPart  string
	fracPart string
}

func parseDecimal(s string) (decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal{}, errors.New("empty number")
	}
	neg := false
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		neg = true
		s = s[1:]
	}
	if s == "" {
		return decimal{}, errors.New("invalid number: " + "")
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return decimal{}, errors.New("invalid number: multiple decimal points")
	}
	intPart := strings.TrimLeft(parts[0], "0")
	if intPart == "" {
		intPart = "0"
	}
	for _, r := range intPart {
		if r < '0' || r > '9' {
			return decimal{}, errors.New("invalid digit in integer part")
		}
	}
	frac := ""
	if len(parts) == 2 {
		frac = parts[1]
		for _, r := range frac {
			if r < '0' || r > '9' {
				return decimal{}, errors.New("invalid digit in fraction part")
			}
		}
	}
	return decimal{neg: neg, intPart: intPart, fracPart: frac}, nil
}

// roundTo 返回四舍五入（远离零方向）到 digits 个小数位后的整数与小数串。
func (d decimal) roundTo(digits int) (string, string) {
	frac := d.fracPart
	if len(frac) < digits {
		frac = frac + strings.Repeat("0", digits-len(frac))
	}
	intPart := d.intPart
	if len(frac) > digits {
		carry := false
		if frac[digits] >= '5' {
			carry = true
		}
		frac = frac[:digits]
		if carry {
			intPart, frac = addHalfUnit(intPart, frac)
		}
	}
	return intPart, frac
}

// addHalfUnit 在整数+小数拼接值上加 1 个最小单位，处理连续进位。
func addHalfUnit(intPart, frac string) (string, string) {
	digits := []byte(frac)
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] < '9' {
			digits[i]++
			return intPart, string(digits)
		}
		digits[i] = '0'
	}
	ints := []byte(intPart)
	for i := len(ints) - 1; i >= 0; i-- {
		if ints[i] < '9' {
			ints[i]++
			return string(ints), string(digits)
		}
		ints[i] = '0'
	}
	return "1" + string(ints), string(digits)
}

// scalePercent 把小数表示的值乘以 100，用于百分比展示。
func (d decimal) scalePercent() decimal {
	combined := d.intPart + d.fracPart
	scaled := combined + "00"
	splitAt := len(d.fracPart)
	var intPart, fracPart string
	if splitAt == 0 {
		intPart, fracPart = scaled, ""
	} else {
		intPart = strings.TrimLeft(scaled[:len(scaled)-splitAt], "0")
		if intPart == "" {
			intPart = "0"
		}
		fracPart = scaled[len(scaled)-splitAt:]
	}
	return decimal{neg: d.neg, intPart: intPart, fracPart: fracPart}
}
