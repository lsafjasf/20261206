package formula

import (
	"fmt"
	"strings"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokString
	tokIdent
	tokOp
)

type token struct {
	kind tokenKind
	text string
	num  float64
	pos  int
}

func lex(input string) ([]token, error) {
	var out []token
	for i := 0; i < len(input); {
		c := input[i]
		if isSpace(c) {
			i++
			continue
		}
		if c >= '0' && c <= '9' || c == '.' && i+1 < len(input) && isDigit(input[i+1]) {
			start := i
			for i < len(input) && (isDigit(input[i]) || input[i] == '.') {
				i++
			}
			if i < len(input) && (input[i] == 'e' || input[i] == 'E') {
				i++
				if i < len(input) && (input[i] == '+' || input[i] == '-') {
					i++
				}
				for i < len(input) && isDigit(input[i]) {
					i++
				}
			}
			raw := input[start:i]
			var n float64
			if _, err := fmt.Sscan(raw, &n); err != nil {
				return nil, fmt.Errorf("formula: invalid number %q at %d", raw, start)
			}
			out = append(out, token{kind: tokNumber, text: raw, num: n, pos: start})
			continue
		}
		if c == '"' {
			start := i
			i++
			var b strings.Builder
			for i < len(input) && input[i] != '"' {
				if input[i] == '\\' && i+1 < len(input) {
					i++
					b.WriteByte(input[i])
					i++
					continue
				}
				b.WriteByte(input[i])
				i++
			}
			if i >= len(input) {
				return nil, fmt.Errorf("formula: unterminated string at %d", start)
			}
			i++
			out = append(out, token{kind: tokString, text: b.String(), pos: start})
			continue
		}
		if c == '\'' {
			start := i
			i++
			var b strings.Builder
			for i < len(input) {
				if input[i] == '\'' {
					if i+1 < len(input) && input[i+1] == '\'' {
						b.WriteByte('\'')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(input[i])
				i++
			}
			out = append(out, token{kind: tokIdent, text: b.String(), pos: start})
			continue
		}
		if isIdentStart(c) {
			start := i
			for i < len(input) && isIdentPart(input[i]) {
				i++
			}
			out = append(out, token{kind: tokIdent, text: input[start:i], pos: start})
			continue
		}
		if i+1 < len(input) {
			two := input[i : i+2]
			switch two {
			case "<=", ">=", "<>", "!=":
				out = append(out, token{kind: tokOp, text: two, pos: i})
				i += 2
				continue
			}
		}
		if strings.ContainsRune("+-*/^%&:,()=<>!", rune(c)) {
			out = append(out, token{kind: tokOp, text: string(c), pos: i})
			i++
			continue
		}
		return nil, fmt.Errorf("formula: unexpected character %q at %d", c, i)
	}
	out = append(out, token{kind: tokEOF, pos: len(input)})
	return out, nil
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentStart(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || isDigit(c) || c == '.'
}
