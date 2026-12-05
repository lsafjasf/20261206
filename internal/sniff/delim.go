package sniff

import (
	"encoding/csv"
	"io"
	"sort"
	"strings"

	"csvimport/internal/model"
)

// DefaultCandidateDelimiters are the separators commonly seen in CSV exports.
var DefaultCandidateDelimiters = []rune{',', ';', '\t', '|', ':'}

const defaultSampleRows = 50

// DelimiterResult is the winning delimiter plus per-candidate distributions.
type DelimiterResult struct {
	Delimiter rune
	Score     float64
	Stats     []model.DelimiterStat
	Rows      int
}

// DetectDelimiter splits the decoded text into sample lines and scores each
// candidate delimiter by how consistently it produces the same field count,
// with a bonus for multi-field rows.
func DetectDelimiter(text string, candidates []rune, maxRows int) DelimiterResult {
	if len(candidates) == 0 {
		candidates = DefaultCandidateDelimiters
	}
	if maxRows <= 0 {
		maxRows = defaultSampleRows
	}

	lines := sampleLines(text, maxRows)
	stats := make([]model.DelimiterStat, 0, len(candidates))
	for _, d := range candidates {
		stat := scoreDelimiter(lines, d)
		stats = append(stats, stat)
	}

	sort.SliceStable(stats, func(i, j int) bool { return stats[i].Score > stats[j].Score })
	if len(stats) == 0 || stats[0].Score <= 0 {
		return DelimiterResult{Delimiter: ',', Stats: stats, Rows: len(lines)}
	}
	return DelimiterResult{
		Delimiter: []rune(stats[0].Delimiter)[0],
		Score:     stats[0].Score,
		Stats:     stats,
		Rows:      len(lines),
	}
}

func scoreDelimiter(lines []string, delim rune) model.DelimiterStat {
	hist := make(map[int]int)
	consistent := 0
	evaluated := 0

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		evaluated++
		fields := splitFields(line, delim)
		hist[len(fields)]++
	}

	modeCount, modeRows := 0, 0
	for count, rows := range hist {
		if rows > modeRows || (rows == modeRows && count > modeCount) {
			modeCount, modeRows = count, rows
		}
	}
	if evaluated > 0 {
		consistent = modeRows
	}

	// Consistency dominates; delimiters that yield one field for every row are
	// treated as non-separators and score zero.
	consistency := 0.0
	if evaluated > 0 {
		consistency = float64(modeRows) / float64(evaluated)
	}
	multiField := 0.0
	if modeCount > 1 {
		multiField = 1 - 1/float64(modeCount)
	}
	score := 0.0
	if modeCount > 1 {
		score = consistency*0.8 + multiField*0.2
	}

	return model.DelimiterStat{
		Delimiter:      string(delim),
		FieldCountHist: hist,
		RowsEvaluated:  evaluated,
		ModeFieldCount: modeCount,
		ConsistentRows: consistent,
		Score:          score,
	}
}

// splitFields honors CSV quoting so nested quotes and quoted delimiters do not
// inflate the field count.
func splitFields(line string, delim rune) []string {
	r := csv.NewReader(strings.NewReader(line))
	r.Comma = delim
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rec, err := r.Read()
	if err != nil && err != io.EOF {
		// Fall back to a literal split for unreadable lines.
		return strings.Split(line, string(delim))
	}
	return rec
}

func sampleLines(text string, maxRows int) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > maxRows {
		lines = lines[:maxRows]
	}
	out := lines[:0]
	for _, line := range lines {
		out = append(out, strings.TrimSuffix(line, "\r"))
	}
	return out
}
