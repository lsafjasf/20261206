// Package index builds per-page-version evidence indexes over the three
// answerable channels: slide body text, speaker notes and figure captions.
package index

import (
	"sort"

	"slideqa/internal/deck"
)

// Channel identifiers used in receipts and source mappings.
const (
	ChannelBody   = "body"
	ChannelNotes  = "notes"
	ChannelFigure = "figure"
)

// SourceRef fully locates one piece of evidence.
type SourceRef struct {
	Channel   string     `json:"channel"`
	DeckID    string     `json:"deckId"`
	Version   string     `json:"version"`
	PageID    string     `json:"pageId"`
	PageNum   int        `json:"pageNum"`
	ShapeID   string     `json:"shapeId,omitempty"`
	ShapeKind string     `json:"shapeKind,omitempty"`
	Label     string     `json:"label,omitempty"`
	Region    *deck.Rect `json:"region,omitempty"`
	Excerpt   string     `json:"excerpt"`
}

// Evidence is one indexed, searchable unit of evidence.
type Evidence struct {
	Source SourceRef      `json:"source"`
	Fact   deck.Fact      `json:"fact"`
	Tokens map[string]int `json:"-"`
}

// Conflict describes two contradictory facts sharing a subject on one page.
type Conflict struct {
	Subject string      `json:"subject"`
	Values  []string    `json:"values"`
	Sources []SourceRef `json:"sources"`
}

// PageIndex aggregates evidence and channel coverage for one page version.
type PageIndex struct {
	PageID   string
	PageNum  int
	Title    string
	Evidence []Evidence
	// ChannelPresent reports which channels carry usable evidence.
	ChannelPresent map[string]bool
	// NotesMissing is true when the deck explicitly has no notes block (null).
	NotesMissing bool
	Conflicts    []Conflict
}

// VersionIndex is the evidence index of one deck version.
type VersionIndex struct {
	DeckID  string
	Version string
	Pages   map[string]*PageIndex
	Order   []string // page ids in page-number order
}

// Index holds every versioned deck index, keyed by deck id then version.
type Index struct {
	versions map[string]map[string]*VersionIndex
}

// Build constructs the full index from a deck registry.
func Build(registry *deck.Registry) *Index {
	idx := &Index{versions: map[string]map[string]*VersionIndex{}}
	for _, deckID := range registry.DeckIDs() {
		idx.versions[deckID] = map[string]*VersionIndex{}
		for _, version := range registry.Versions(deckID) {
			d, err := registry.Get(deckID, version)
			if err != nil {
				continue
			}
			idx.versions[deckID][version] = buildVersion(d)
		}
	}
	return idx
}

// Version returns a built version index.
func (i *Index) Version(deckID, version string) (*VersionIndex, error) {
	deckVersions, ok := i.versions[deckID]
	if !ok {
		return nil, unknownDeckError(deckID)
	}
	vi, ok := deckVersions[version]
	if !ok {
		return nil, unknownVersionError(deckID, version)
	}
	return vi, nil
}

func buildVersion(d *deck.Deck) *VersionIndex {
	vi := &VersionIndex{
		DeckID:  d.DeckID,
		Version: d.Version,
		Pages:   map[string]*PageIndex{},
	}
	pages := append([]deck.Page(nil), d.Pages...)
	sort.Slice(pages, func(a, b int) bool { return pages[a].Number < pages[b].Number })
	for _, page := range pages {
		pi := &PageIndex{
			PageID:         page.PageID,
			PageNum:        page.Number,
			Title:          page.Title,
			ChannelPresent: map[string]bool{},
			NotesMissing:   page.Notes == nil,
		}
		pi.Evidence = append(pi.Evidence, bodyEvidence(d, &page)...)
		pi.Evidence = append(pi.Evidence, notesEvidence(d, &page)...)
		pi.Evidence = append(pi.Evidence, figureEvidence(d, &page)...)
		for _, ev := range pi.Evidence {
			pi.ChannelPresent[ev.Source.Channel] = true
		}
		pi.Conflicts = detectConflicts(pi.Evidence)
		vi.Pages[page.PageID] = pi
		vi.Order = append(vi.Order, page.PageID)
	}
	return vi
}
