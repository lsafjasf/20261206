package qa

import (
	"fmt"
	"sort"
	"strings"

	"slideqa/internal/deck"
	"slideqa/internal/index"
)

var channelOrder = []string{index.ChannelBody, index.ChannelNotes, index.ChannelFigure}

var notesKeywords = []string{"讲稿", "备注", "演讲", "口播", "speaker", "notes"}
var figureKeywords = []string{"图", "图表", "图形", "区域", "figure", "chart", "diagram"}

// Engine runs questions over the indexed decks.
type Engine struct {
	idx *index.Index
	reg *deck.Registry
}

// NewEngine wires the index (and registry, for raw channel inspection).
func NewEngine(idx *index.Index, reg *deck.Registry) *Engine {
	return &Engine{idx: idx, reg: reg}
}

// Ask executes one question. The returned response is self-contained and can
// be persisted verbatim as the answer snapshot.
func (e *Engine) Ask(req AskRequest) (*AskResponse, error) {
	if strings.TrimSpace(req.Question) == "" {
		return nil, fmt.Errorf("question must not be empty")
	}
	vi, err := e.idx.Version(req.DeckID, req.Version)
	if err != nil {
		return nil, err
	}
	maxPages := req.MaxPages
	if maxPages <= 0 {
		maxPages = 3
	}

	query := tokenizeQuestion(req.Question)
	matches := vi.Search(query)
	matches = pruneWeakMatches(matches)
	if len(matches) > maxPages {
		matches = matches[:maxPages]
	}

	resp := &AskResponse{
		DeckID:   req.DeckID,
		Version:  req.Version,
		Question: req.Question,
		Coverage: emptyCoverage(),
	}

	notesWanted := containsAny(req.Question, notesKeywords)
	figureWanted := containsAny(req.Question, figureKeywords)

	if len(matches) == 0 {
		resp.Status = StatusInsufficientEvidence
		resp.Reason = "no body, notes or figure-caption evidence matches the question"
		return resp, nil
	}

	conflictPages := 0
	var blocks []string
	var mappings []SourceMapping

	for _, match := range matches {
		pageEvidence := match.AllEvidence
		receipt := Receipt{
			PageID:       match.PageID,
			PageNum:      match.PageNum,
			Title:        match.Title,
			Coverage:     coverageFromEvidence(pageEvidence),
			NotesMissing: match.NotesMissing,
			Conflicts:    match.Conflicts,
			Status:       StatusAnswered,
		}
		receipt.Channels = sortedChannels(receipt.Coverage)
		receipt.Sources = dedupeSources(pageEvidence)

		if len(match.Conflicts) > 0 {
			conflictPages++
			receipt.Status = StatusConflict
		}

		for _, ev := range pageEvidence {
			resp.Coverage[ev.Source.Channel] = true
			mappings = append(mappings, SourceMapping{
				Claim:  ev.Fact.Text,
				Source: ev.Source,
			})
		}

		blocks = append(blocks, buildAnswerBlock(receipt, pageEvidence))

		if notesWanted && !receipt.Coverage[index.ChannelNotes] {
			if match.NotesMissing {
				resp.Warnings = append(resp.Warnings,
					fmt.Sprintf("page %d (%s): speaker notes are missing; no answer inferred from images", match.PageNum, match.PageID))
			} else {
				resp.Warnings = append(resp.Warnings,
					fmt.Sprintf("page %d (%s): speaker notes do not mention the question", match.PageNum, match.PageID))
			}
		}
		if figureWanted && hasCaptionlessShape(e.reg, req.DeckID, req.Version, match.PageID) {
			resp.Warnings = append(resp.Warnings,
				fmt.Sprintf("page %d (%s): captionless graphic regions are not used as evidence", match.PageNum, match.PageID))
		}

		resp.Receipts = append(resp.Receipts, receipt)
	}

	resp.SourceMapping = dedupeMappings(mappings)

	switch {
	case notesWanted && !resp.Coverage[index.ChannelNotes]:
		resp.Status = StatusInsufficientEvidence
		resp.Reason = "the question requires speaker notes, but no notes evidence is available"
		resp.Answer = strings.Join(blocks, "\n")
	case conflictPages > 0:
		resp.Status = StatusConflict
		resp.Reason = fmt.Sprintf("%d page(s) contain contradictory same-page sources; resolve before trusting the answer", conflictPages)
		resp.Answer = strings.Join(blocks, "\n")
	default:
		resp.Status = StatusAnswered
		resp.Answer = strings.Join(blocks, "\n")
	}
	return resp, nil
}

func emptyCoverage() map[string]bool {
	return map[string]bool{
		index.ChannelBody:   false,
		index.ChannelNotes:  false,
		index.ChannelFigure: false,
	}
}

func coverageFromEvidence(evidence []index.Evidence) map[string]bool {
	cov := emptyCoverage()
	for _, ev := range evidence {
		cov[ev.Source.Channel] = true
	}
	return cov
}

func sortedChannels(cov map[string]bool) []string {
	var out []string
	for _, ch := range channelOrder {
		if cov[ch] {
			out = append(out, ch)
		}
	}
	return out
}

func dedupeSources(evidence []index.Evidence) []index.SourceRef {
	seen := map[string]bool{}
	var out []index.SourceRef
	for _, ev := range evidence {
		key := sourceKey(ev.Source)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ev.Source)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := channelRank(out[i].Channel), channelRank(out[j].Channel)
		if ci != cj {
			return ci < cj
		}
		return out[i].ShapeID < out[j].ShapeID
	})
	return out
}

func dedupeMappings(in []SourceMapping) []SourceMapping {
	seen := map[string]bool{}
	var out []SourceMapping
	for _, m := range in {
		key := m.Claim + "|" + sourceKey(m.Source)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m)
	}
	return out
}

func channelRank(ch string) int {
	for i, c := range channelOrder {
		if c == ch {
			return i
		}
	}
	return len(channelOrder)
}

func sourceKey(ref index.SourceRef) string {
	return strings.Join([]string{
		ref.Channel, ref.PageID, ref.ShapeID, ref.Excerpt,
	}, "|")
}

func containsAny(text string, keywords []string) bool {
	lower := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// tokenizeQuestion drops channel-intent keywords (讲稿/图表/...) from the
// query. Those words state which channels the answer must use, not the subject
// being asked about, so indexing them would pull unrelated pages into the hits.
func tokenizeQuestion(question string) map[string]int {
	// Strip channel-intent phrases before tokenizing so cross-word bigrams
	// (e.g. "稿和", "表说") cannot survive as pseudo subject terms.
	stripped := strings.ToLower(question)
	keywords := append(append([]string{}, notesKeywords...), figureKeywords...)
	sort.Slice(keywords, func(i, j int) bool { return len(keywords[i]) > len(keywords[j]) })
	for _, kw := range keywords {
		stripped = strings.ReplaceAll(stripped, strings.ToLower(kw), " ")
	}
	tokens := index.Tokenize(stripped)
	stop := map[string]bool{}
	for _, filler := range []string{
		"请", "结合", "和", "与", "什么", "多少", "哪些", "怎么", "如何",
		"是", "的", "有", "页", "说", "明", "说明", "流", "程", "图", "表",
		"？", "?",
	} {
		for token := range index.Tokenize(filler) {
			stop[token] = true
		}
	}
	for token := range tokens {
		if stop[token] {
			delete(tokens, token)
			continue
		}
		// Drop residual bigrams that contain a filler or intent character,
		// e.g. "请结", "表说", "明有", "是多".
		if len([]rune(token)) == 2 {
			runes := []rune(token)
			if stop[string(runes[0])] || stop[string(runes[1])] {
				delete(tokens, token)
			}
		}
	}
	return tokens
}

// pruneWeakMatches keeps pages whose best-evidence score is at least half of
// the top hit's score, so incidental single-term overlaps cannot attach an
// unrelated conflict page to an otherwise clean answer.
func pruneWeakMatches(matches []index.PageMatch) []index.PageMatch {
	if len(matches) <= 1 {
		return matches
	}
	top := matches[0].Score
	cutoff := (top + 1) / 2
	topCoverage := matches[0].CoverageRatio
	out := matches[:0]
	for _, match := range matches {
		if match.Score >= cutoff && (topCoverage < 0.34 || match.CoverageRatio >= topCoverage*0.5) {
			out = append(out, match)
		}
	}
	return out
}

func hasCaptionlessShape(reg *deck.Registry, deckID, version, pageID string) bool {
	if reg == nil {
		return false
	}
	d, err := reg.Get(deckID, version)
	if err != nil {
		return false
	}
	page := d.FindPage(pageID)
	if page == nil {
		return false
	}
	for _, shape := range page.Shapes {
		if shape.Caption == "" && len(shape.Facts) == 0 {
			return true
		}
	}
	return false
}
