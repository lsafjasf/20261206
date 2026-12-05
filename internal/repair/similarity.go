package repair

import (
	"math"
	"strings"
	"time"
)

// bigrams returns the set of adjacent rune pairs of a string.
func bigrams(s string) map[string]struct{} {
	runes := []rune(strings.TrimSpace(s))
	set := map[string]struct{}{}
	if len(runes) < 2 {
		if len(runes) == 1 {
			set[string(runes)] = struct{}{}
		}
		return set
	}
	for i := 0; i < len(runes)-1; i++ {
		set[string(runes[i:i+2])] = struct{}{}
	}
	return set
}

// jaccard is the size of the intersection divided by the union of two sets.
func jaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	intersection := 0
	for k := range a {
		if _, ok := b[k]; ok {
			intersection++
		}
	}
	union := len(a) + len(b) - intersection
	return float64(intersection) / float64(union)
}

// titleSimilarity compares two titles with rune-bigram Jaccard similarity.
func titleSimilarity(a, b string) float64 {
	return round4(jaccard(bigrams(a), bigrams(b)))
}

// contentSimilarity compares titles, excerpts and key facts jointly.
func contentSimilarity(citeTitle, candTitle string, citeFacts, candFacts []string) float64 {
	titleScore := jaccard(bigrams(citeTitle), bigrams(candTitle))
	factScore := factOverlap(citeFacts, candFacts)
	// Key facts carry the substantive content; the title overlap is secondary.
	return round4(0.4*titleScore + 0.6*factScore)
}

// factOverlap scores how many citation facts have a close candidate fact.
func factOverlap(citeFacts, candFacts []string) float64 {
	if len(citeFacts) == 0 {
		return 0
	}
	matches := 0
	for _, fact := range citeFacts {
		best := 0.0
		factSet := bigrams(fact)
		for _, cand := range candFacts {
			if score := jaccard(factSet, bigrams(cand)); score > best {
				best = score
			}
		}
		if best >= 0.45 {
			matches++
		}
	}
	return float64(matches) / float64(len(citeFacts))
}

// countFactMatches returns the number of citation facts with a close match.
func countFactMatches(citeFacts, candFacts []string) int {
	matches := 0
	for _, fact := range citeFacts {
		best := 0.0
		factSet := bigrams(fact)
		for _, cand := range candFacts {
			if score := jaccard(factSet, bigrams(cand)); score > best {
				best = score
			}
		}
		if best >= 0.45 {
			matches++
		}
	}
	return matches
}

// parseDate tolerates RFC3339 timestamps and date-only values.
func parseDate(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, true
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// sameDay reports whether two timestamps fall on the same calendar day.
func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// dayDelta returns the absolute difference in whole calendar days.
func dayDelta(a, b time.Time) int {
	dayA := a.Truncate(24 * time.Hour)
	dayB := b.Truncate(24 * time.Hour)
	delta := math.Abs(dayA.Sub(dayB).Hours() / 24)
	return int(delta)
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
