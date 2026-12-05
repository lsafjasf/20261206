package index

import (
	"fmt"
	"sort"
)

// PageMatch is one search hit: the page plus every evidence item that matched.
type PageMatch struct {
	PageID  string
	PageNum int
	Title   string
	Score   int
	// CoverageRatio is the fraction of distinct query tokens found on the page.
	CoverageRatio float64
	// Evidence holds only the items that matched the query...
	Evidence []Evidence
	// ...while AllEvidence carries every evidence item on the matched page so
	// callers can answer from all three channels on the same page together.
	AllEvidence []Evidence
	Conflicts   []Conflict
	// NotesMissing mirrors the page index so callers cannot mistake an empty
	// hit list for "no notes": the notes channel may simply not exist.
	NotesMissing bool
}

// Search ranks pages of a version index against the query. Only pages with at
// least one matching evidence item are returned, best query-token coverage
// first (raw overlap score breaks ties).
func (vi *VersionIndex) Search(queryTokens map[string]int) []PageMatch {
	var matches []PageMatch
	distinctQuery := len(queryTokens)
	for _, pageID := range vi.Order {
		pi := vi.Pages[pageID]
		match := PageMatch{
			PageID:       pi.PageID,
			PageNum:      pi.PageNum,
			Title:        pi.Title,
			Conflicts:    pi.Conflicts,
			NotesMissing: pi.NotesMissing,
			AllEvidence:  pi.Evidence,
		}
		best := 0
		matchedTerms := map[string]bool{}
		for _, ev := range pi.Evidence {
			score := overlapScore(queryTokens, ev.Tokens)
			if score == 0 {
				continue
			}
			for token := range queryTokens {
				if _, ok := ev.Tokens[token]; ok {
					matchedTerms[token] = true
				}
			}
			match.Evidence = append(match.Evidence, ev)
			if score > best {
				best = score
			}
		}
		if len(match.Evidence) == 0 {
			continue
		}
		match.Score = best
		if distinctQuery > 0 {
			match.CoverageRatio = float64(len(matchedTerms)) / float64(distinctQuery)
		}
		matches = append(matches, match)
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].CoverageRatio != matches[j].CoverageRatio {
			return matches[i].CoverageRatio > matches[j].CoverageRatio
		}
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		return matches[i].PageNum < matches[j].PageNum
	})
	return matches
}

// overlapScore sums the indexed term frequency of every queried token, which
// rewards repeated query terms and multi-token (bigram) overlaps.
func overlapScore(query, doc map[string]int) int {
	score := 0
	for token := range query {
		if freq, ok := doc[token]; ok {
			score += freq
		}
	}
	return score
}

// LookupPage returns the page index by stable id.
func (vi *VersionIndex) LookupPage(pageID string) (*PageIndex, error) {
	pi, ok := vi.Pages[pageID]
	if !ok {
		return nil, fmt.Errorf("version %s has no page %q", vi.Version, pageID)
	}
	return pi, nil
}
