// Package diff computes rune-level longest-common-subsequence diffs so the
// evidence tree can carry a concrete difference range for every pair.
package diff

import (
	"strings"

	"datasentinel/internal/domain"
)

// Compare returns a DiffRange describing how `from` turns into `to`.
func Compare(from, to string) domain.DiffRange {
	fromRunes := []rune(from)
	toRunes := []rune(to)

	lcs := backtrackLCS(fromRunes, toRunes, lcsTable(fromRunes, toRunes))

	var hunks []domain.Hunk
	common, deleted, inserted := 0, 0, 0

	fi, ti := 0, 0
	for _, pair := range lcs {
		if fi < pair.from || ti < pair.to {
			hunks = append(hunks, domain.Hunk{
				FromStart: fi,
				FromEnd:   pair.from,
				ToStart:   ti,
				ToEnd:     pair.to,
				Deleted:   string(fromRunes[fi:pair.from]),
				Inserted:  string(toRunes[ti:pair.to]),
			})
			deleted += pair.from - fi
			inserted += pair.to - ti
		}
		common++
		fi = pair.from + 1
		ti = pair.to + 1
	}
	if fi < len(fromRunes) || ti < len(toRunes) {
		hunks = append(hunks, domain.Hunk{
			FromStart: fi,
			FromEnd:   len(fromRunes),
			ToStart:   ti,
			ToEnd:     len(toRunes),
			Deleted:   string(fromRunes[fi:]),
			Inserted:  string(toRunes[ti:]),
		})
		deleted += len(fromRunes) - fi
		inserted += len(toRunes) - ti
	}

	return domain.DiffRange{
		CommonRunes:   common,
		DeletedRunes:  deleted,
		InsertedRunes: inserted,
		FromLength:    len(fromRunes),
		ToLength:      len(toRunes),
		Hunks:         hunks,
	}
}

type indexPair struct {
	from, to int
}

func lcsTable(a, b []rune) [][]int {
	table := make([][]int, len(a)+1)
	for i := range table {
		table[i] = make([]int, len(b)+1)
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				table[i][j] = table[i-1][j-1] + 1
			} else if table[i-1][j] >= table[i][j-1] {
				table[i][j] = table[i-1][j]
			} else {
				table[i][j] = table[i][j-1]
			}
		}
	}
	return table
}

func backtrackLCS(a, b []rune, table [][]int) []indexPair {
	out := make([]indexPair, 0, table[len(a)][len(b)])
	i, j := len(a), len(b)
	for i > 0 && j > 0 {
		if a[i-1] == b[j-1] {
			out = append(out, indexPair{from: i - 1, to: j - 1})
			i--
			j--
		} else if table[i-1][j] >= table[i][j-1] {
			i--
		} else {
			j--
		}
	}
	// Reverse because backtracking walks the sequences backwards.
	for left, right := 0, len(out)-1; left < right; left, right = left+1, right-1 {
		out[left], out[right] = out[right], out[left]
	}
	return out
}

// Summary renders a compact, human-readable summary of a diff range.
func Summary(d domain.DiffRange) string {
	var b strings.Builder
	b.WriteString("hunks=")
	b.WriteString(itoa(len(d.Hunks)))
	b.WriteString(" common=")
	b.WriteString(itoa(d.CommonRunes))
	b.WriteString(" deleted=")
	b.WriteString(itoa(d.DeletedRunes))
	b.WriteString(" inserted=")
	b.WriteString(itoa(d.InsertedRunes))
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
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
