// Package csvio parses decoded CSV text while quarantining bad rows instead
// of aborting the whole import.
package csvio

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"csvimport/internal/model"
)

// Options configures a parse run.
type Options struct {
	Delimiter    rune
	ExpectFields int
	PreviewRows  int
}

// Result is the full parse outcome.
type Result struct {
	Header     []string
	Rows       [][]string
	BadRows    []model.BadRow
	TotalRows  int
	FieldCount int
}

// Parse reads all records. Rows whose field count differs from the header or
// that contain unrecoverable quote errors are moved to the quarantine slice,
// keeping good rows available for preview and import.
func Parse(text string, opts Options) Result {
	delimiter := opts.Delimiter
	if delimiter == 0 {
		delimiter = ','
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = delimiter
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1

	res := Result{}
	lineNumber := 0
	expected := opts.ExpectFields

	for {
		rec, err := reader.Read()
		lineNumber++
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			res.BadRows = append(res.BadRows, model.BadRow{
				LineNumber:    lineNumber,
				Raw:           rawLine(text, lineNumber),
				Error:         err.Error(),
				QuarantinedAt: time.Now().UTC(),
			})
			continue
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}

		if res.Header == nil {
			res.Header = rec
			res.FieldCount = len(rec)
			if expected == 0 {
				expected = len(rec)
			}
			continue
		}

		res.TotalRows++
		if hasReplacementRune(rec) {
			res.BadRows = append(res.BadRows, model.BadRow{
				LineNumber:    lineNumber,
				Raw:           strings.Join(rec, string(delimiter)),
				Fields:        rec,
				Error:         "encoding error: byte sequence replaced with U+FFFD (mixed or wrong encoding)",
				QuarantinedAt: time.Now().UTC(),
			})
			continue
		}
		if expected > 0 && len(rec) != expected {
			res.BadRows = append(res.BadRows, model.BadRow{
				LineNumber:    lineNumber,
				Raw:           strings.Join(rec, string(delimiter)),
				Fields:        rec,
				Error:         fieldCountError(len(rec), expected),
				QuarantinedAt: time.Now().UTC(),
			})
			continue
		}
		res.Rows = append(res.Rows, rec)
	}
	return res
}

func hasReplacementRune(rec []string) bool {
	for _, field := range rec {
		if strings.ContainsRune(field, utf8.RuneError) {
			return true
		}
	}
	return false
}

// Preview limits a parsed result to the first n good rows for UI rendering.
func Preview(res Result, n int) [][]string {
	if n <= 0 || n >= len(res.Rows) {
		return res.Rows
	}
	return res.Rows[:n]
}

func fieldCountError(got, want int) string {
	return "csv: field count mismatch: got " + itoa(got) + " fields, header has " + itoa(want)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func rawLine(text string, target int) string {
	for i, line := range strings.Split(text, "\n") {
		if i+1 == target {
			return strings.TrimSuffix(line, "\r")
		}
	}
	return ""
}
