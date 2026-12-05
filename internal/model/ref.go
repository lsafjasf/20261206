package model

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Ref is an absolute spreadsheet address. Row and column are one-based.
type Ref struct {
	Sheet string `json:"sheet"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
}

func (r Ref) String() string {
	return quoteSheet(r.Sheet) + "!" + r.A1()
}

func (r Ref) A1() string {
	return ColumnName(r.Col) + strconv.Itoa(r.Row)
}

func (r Ref) Key() string { return r.String() }

// ParseRef parses A1, $A$1, Sheet!A1, and 'Sheet Name'!A1 notation.
// emptySheet is used when the reference does not include a sheet name.
func ParseRef(input, emptySheet string) (Ref, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return Ref{}, fmt.Errorf("empty cell reference")
	}
	sheet := emptySheet
	addr := s
	if bang := lastBangOutsideQuotes(s); bang >= 0 {
		rawSheet := strings.TrimSpace(s[:bang])
		addr = strings.TrimSpace(s[bang+1:])
		unquoted, err := unquoteSheet(rawSheet)
		if err != nil {
			return Ref{}, err
		}
		sheet = unquoted
	}
	addr = strings.ReplaceAll(addr, "$", "")
	if sheet == "" {
		return Ref{}, fmt.Errorf("cell reference %q has no sheet", input)
	}
	row, col, err := parseA1(addr)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Sheet: sheet, Row: row, Col: col}, nil
}

// Range is an inclusive rectangular range. End may be before Start in one
// dimension; callers should normalize it before enumeration.
type Range struct {
	Sheet string `json:"sheet"`
	Start Ref    `json:"start"`
	End   Ref    `json:"end"`
}

func (r Range) Normalized() Range {
	out := r
	if out.Start.Row > out.End.Row {
		out.Start.Row, out.End.Row = out.End.Row, out.Start.Row
	}
	if out.Start.Col > out.End.Col {
		out.Start.Col, out.End.Col = out.End.Col, out.Start.Col
	}
	return out
}

func (r Range) String() string {
	n := r.Normalized()
	return quoteSheet(r.Sheet) + "!" + n.Start.A1() + ":" + n.End.A1()
}

func ParseRange(input, emptySheet string) (Range, error) {
	parts := splitRange(input)
	if len(parts) != 2 {
		return Range{}, fmt.Errorf("invalid range %q", input)
	}
	a, err := ParseRef(parts[0], emptySheet)
	if err != nil {
		return Range{}, err
	}
	b, err := ParseRef(parts[1], a.Sheet)
	if err != nil {
		return Range{}, err
	}
	return Range{Sheet: a.Sheet, Start: a, End: b}.Normalized(), nil
}

func splitRange(s string) []string {
	inQuote := false
	for i, r := range s {
		switch r {
		case '\'':
			inQuote = !inQuote
		case ':':
			if !inQuote {
				return []string{s[:i], s[i+1:]}
			}
		}
	}
	return []string{s}
}

func lastBangOutsideQuotes(s string) int {
	idx := -1
	inQuote := false
	for i, r := range s {
		switch r {
		case '\'':
			inQuote = !inQuote
		case '!':
			if !inQuote {
				idx = i
			}
		}
	}
	return idx
}

func unquoteSheet(s string) (string, error) {
	if !strings.HasPrefix(s, "'") {
		return s, nil
	}
	if !strings.HasSuffix(s, "'") || len(s) < 2 {
		return "", fmt.Errorf("unterminated quoted sheet %q", s)
	}
	inner := s[1 : len(s)-1]
	return strings.ReplaceAll(inner, "''", "'"), nil
}

func quoteSheet(s string) string {
	if s == "" {
		return "''"
	}
	if strings.ContainsAny(s, " !'") {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return s
}

var a1Pattern = regexp.MustCompile(`^([A-Za-z]{1,3})([1-9][0-9]*)$`)

func parseA1(addr string) (row, col int, err error) {
	m := a1Pattern.FindStringSubmatch(addr)
	if m == nil {
		return 0, 0, fmt.Errorf("invalid A1 address %q", addr)
	}
	col = ColumnNumber(m[1])
	row, err = strconv.Atoi(m[2])
	if err != nil || col <= 0 {
		return 0, 0, fmt.Errorf("invalid A1 address %q", addr)
	}
	return row, col, nil
}

func ColumnName(col int) string {
	if col <= 0 {
		return ""
	}
	out := ""
	for col > 0 {
		col--
		out = string(rune('A'+col%26)) + out
		col /= 26
	}
	return out
}

func ColumnNumber(name string) int {
	out := 0
	for _, r := range strings.ToUpper(name) {
		if r < 'A' || r > 'Z' {
			return 0
		}
		out = out*26 + int(r-'A'+1)
	}
	return out
}

func RowsInRange(r Range) []int {
	n := r.Normalized()
	rows := make([]int, 0, n.End.Row-n.Start.Row+1)
	for row := n.Start.Row; row <= n.End.Row; row++ {
		rows = append(rows, row)
	}
	return rows
}
