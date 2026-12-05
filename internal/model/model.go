// Package model defines the OCR document domain model and the rules for
// propagating recognition uncertainty from characters up through layout
// regions and quoted paragraphs.
//
// A recognition confidence is not factual trust: it only describes how
// sure the recognizer was about a glyph. Uncertainty therefore flows
// bottom-up (char -> line -> block) and sideways (a quotation inherits
// the uncertainty of the paragraph it cites).
package model

import (
	"fmt"
	"sort"
)

// Box is a rectangle in original image coordinates (pixels, origin at
// the top-left corner of the scanned page).
type Box struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Intersects reports whether two boxes overlap.
func (b Box) Intersects(o Box) bool {
	return b.X < o.X+o.W && o.X < b.X+b.W &&
		b.Y < o.Y+o.H && o.Y < o.Y+b.H
}

// Char is a single recognized glyph with its recognizer confidence.
type Char struct {
	ID         string  `json:"id"`
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	Box        Box     `json:"box"`
	// Confirmed is set by human validation. A confirmed value is factual
	// ground truth for this document and must never be overwritten by
	// re-recognition.
	Confirmed bool `json:"confirmed"`
}

// Uncertainty is the complement of the recognizer confidence.
func (c Char) Uncertainty() float64 { return 1 - c.Confidence }

// Line is a row of characters inside a layout block.
type Line struct {
	ID    string `json:"id"`
	Chars []Char `json:"chars"`
	Box   Box    `json:"box"`
}

// Confidence aggregates character confidence along the line. The line is
// only as trustworthy as its average glyph, penalized by its worst one,
// so a single smudged character drags the whole line down.
func (l Line) Confidence() float64 {
	if len(l.Chars) == 0 {
		return 0
	}
	sum, min := 0.0, 1.0
	for _, c := range l.Chars {
		sum += c.Confidence
		if c.Confidence < min {
			min = c.Confidence
		}
	}
	avg := sum / float64(len(l.Chars))
	return (avg + min) / 2
}

// BlockKind distinguishes body text from quoted paragraphs.
type BlockKind string

const (
	BlockText  BlockKind = "text"
	BlockQuote BlockKind = "quote"
)

// Block is a layout region of the page.
type Block struct {
	ID    string    `json:"id"`
	Kind  BlockKind `json:"kind"`
	Lines []Line    `json:"lines"`
	Box   Box       `json:"box"`
	// Cites lists block IDs this quotation refers to. A quote can never
	// be more certain than the paragraph it quotes.
	Cites []string `json:"cites,omitempty"`
	// EffectiveConfidence is computed by Propagate and includes
	// inherited uncertainty from cited paragraphs.
	EffectiveConfidence float64 `json:"effectiveConfidence"`
}

// Confidence is the block's own layout uncertainty: the weakest line
// dominates, because a paragraph with one unreadable line is not
// trustworthy as a whole.
func (b Block) Confidence() float64 {
	if len(b.Lines) == 0 {
		return 0
	}
	min := 1.0
	for _, l := range b.Lines {
		if c := l.Confidence(); c < min {
			min = c
		}
	}
	return min
}

// Status is the processing state of a document.
type Status string

const (
	StatusPending   Status = "pending"
	StatusProcessed Status = "processed"
	StatusCorrected Status = "corrected"
	StatusDelivered Status = "delivered"
)

// Document is a scanned page under recognition.
type Document struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status Status `json:"status"`
	// Version increments on every mutation (recognition, correction,
	// re-recognition) so clients can detect stale snapshots.
	Version int `json:"version"`
	// RecognizerVersion identifies the OCR engine version that produced
	// the current text, e.g. "mock-v1".
	RecognizerVersion string  `json:"recognizerVersion"`
	Blocks            []Block `json:"blocks"`
}

// Propagate recomputes EffectiveConfidence for every block. Quoted
// paragraphs inherit the uncertainty of each paragraph they cite, so a
// quotation of a shaky source stays shaky even if its own glyphs were
// recognized cleanly.
func (d *Document) Propagate() {
	byID := make(map[string]*Block, len(d.Blocks))
	for i := range d.Blocks {
		byID[d.Blocks[i].ID] = &d.Blocks[i]
	}
	for i := range d.Blocks {
		b := &d.Blocks[i]
		eff := b.Confidence()
		for _, ref := range b.Cites {
			if src, ok := byID[ref]; ok {
				if c := src.Confidence(); c < eff {
					eff = c
				}
			}
		}
		b.EffectiveConfidence = eff
	}
}

// LowConfidenceRegions returns the blocks whose effective confidence
// falls below threshold, ordered by ascending confidence so the worst
// region is highlighted first.
func (d *Document) LowConfidenceRegions(threshold float64) []Block {
	var out []Block
	for _, b := range d.Blocks {
		if b.EffectiveConfidence < threshold {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].EffectiveConfidence < out[j].EffectiveConfidence
	})
	return out
}

// FindChar locates a character by ID.
func (d *Document) FindChar(id string) (*Char, error) {
	for bi := range d.Blocks {
		for li := range d.Blocks[bi].Lines {
			for ci := range d.Blocks[bi].Lines[li].Chars {
				if d.Blocks[bi].Lines[li].Chars[ci].ID == id {
					return &d.Blocks[bi].Lines[li].Chars[ci], nil
				}
			}
		}
	}
	return nil, fmt.Errorf("char %q not found", id)
}
