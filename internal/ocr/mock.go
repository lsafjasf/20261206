// Package ocr provides the recognition engine abstraction and a local
// mock engine. The mock serves deterministic samples (ambiguous glyphs,
// serial numbers) so the uncertainty pipeline can be exercised without
// a real OCR backend.
package ocr

import (
	"fmt"

	"ocrsvc/internal/model"
)

// Engine recognizes a scanned page image into a document model.
type Engine interface {
	// Version identifies the recognizer build, e.g. "mock-v1".
	Version() string
	// Recognize runs OCR over the named sample image.
	Recognize(sample string) (*model.Document, error)
	// Samples lists the mock images available locally.
	Samples() []string
}

// Mock is a deterministic local Engine. Version "mock-v2" simulates an
// upgraded recognizer: some glyphs gain confidence or change value,
// which is what re-recognition merges back into stored documents.
type Mock struct {
	Ver string
}

// NewMock returns a mock engine for the given version ("v1" or "v2").
func NewMock(version string) (*Mock, error) {
	switch version {
	case "v1", "v2":
		return &Mock{Ver: "mock-" + version}, nil
	}
	return nil, fmt.Errorf("unknown mock engine version %q", version)
}

// Version implements Engine.
func (m *Mock) Version() string { return m.Ver }

// Samples implements Engine.
func (m *Mock) Samples() []string { return []string{"ambiguous", "serial"} }

// glyph is one character of a scripted sample line.
type glyph struct {
	ch   string
	conf float64
}

// scriptLine builds a model.Line from glyphs, laying characters out
// left to right with fixed advance so boxes stay in image coordinates.
func scriptLine(id string, y int, glyphs []glyph) model.Line {
	const advance, height = 12, 20
	line := model.Line{ID: id, Box: model.Box{X: 40, Y: y, H: height}}
	for i, g := range glyphs {
		c := model.Char{
			ID:         fmt.Sprintf("%s-c%02d", id, i),
			Text:       g.ch,
			Confidence: g.conf,
			Box:        model.Box{X: 40 + i*advance, Y: y, W: advance, H: height},
		}
		line.Chars = append(line.Chars, c)
	}
	line.Box.W = len(glyphs) * advance
	return line
}

// runes maps a string to glyphs at a uniform confidence.
func runes(s string, conf float64) []glyph {
	out := make([]glyph, 0, len(s))
	for _, r := range s {
		out = append(out, glyph{ch: string(r), conf: conf})
	}
	return out
}

// withConf returns glyphs for s, overriding confidence at the given
// byte offsets (used to plant ambiguous glyphs).
func withConf(s string, conf float64, low map[int]float64) []glyph {
	out := runes(s, conf)
	for i, c := range low {
		out[i].conf = c
	}
	return out
}

// Recognize implements Engine, dispatching to the scripted samples.
func (m *Mock) Recognize(sample string) (*model.Document, error) {
	v2 := m.Ver == "mock-v2"
	switch sample {
	case "ambiguous":
		return ambiguousSample(v2), nil
	case "serial":
		return serialSample(v2), nil
	}
	return nil, fmt.Errorf("unknown sample %q", sample)
}

// ambiguousSample is a page mixing body text with a quotation. v1 reads
// "0" vs "O" and "1" vs "l" poorly; v2 cleans some of them up.
func ambiguousSample(v2 bool) *model.Document {
	// "ORDER 0O11 TOTAL" — the zeros/ones are the ambiguous glyphs.
	digits := withConf("ORDER 0O11 TOTAL", 0.97, map[int]float64{
		6: 0.42, 7: 0.38, 8: 0.45, 9: 0.41,
	})
	if v2 {
		// The upgraded recognizer resolves two of the four glyphs.
		digits[6].conf, digits[8].conf = 0.93, 0.91
	}
	body := model.Block{
		ID:   "b1",
		Kind: model.BlockText,
		Lines: []model.Line{
			scriptLine("b1-l1", 40, runes("FIELD REPORT 7", 0.96)),
			scriptLine("b1-l2", 70, digits),
		},
		Box: model.Box{X: 40, Y: 40, W: 220, H: 50},
	}
	quote := model.Block{
		ID:    "b2",
		Kind:  model.BlockQuote,
		Cites: []string{"b1"},
		Lines: []model.Line{
			scriptLine("b2-l1", 120, runes("AS STATED ABOVE", 0.95)),
		},
		Box: model.Box{X: 40, Y: 120, W: 200, H: 20},
	}
	return &model.Document{
		Name:   "ambiguous",
		Status: model.StatusProcessed,
		Blocks: []model.Block{body, quote},
	}
}

// serialSample is a serial-number label. v1 confuses "5"/"S" and
// "8"/"B"; v2 only improves confidence, never silently rewrites.
func serialSample(v2 bool) *model.Document {
	sn := withConf("SN-5B08-114", 0.95, map[int]float64{
		3: 0.44, 4: 0.40, 6: 0.48,
	})
	if v2 {
		sn[3].conf, sn[4].conf, sn[6].conf = 0.90, 0.88, 0.92
	}
	block := model.Block{
		ID:   "b1",
		Kind: model.BlockText,
		Lines: []model.Line{
			scriptLine("b1-l1", 40, sn),
			scriptLine("b1-l2", 70, runes("MFG 2024-06", 0.96)),
		},
		Box: model.Box{X: 40, Y: 40, W: 180, H: 50},
	}
	return &model.Document{
		Name:   "serial",
		Status: model.StatusProcessed,
		Blocks: []model.Block{block},
	}
}
