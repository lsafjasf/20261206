package model

import "testing"

func char(id string, conf float64) Char {
	return Char{ID: id, Text: "x", Confidence: conf}
}

func TestLineConfidencePenalizesWorstChar(t *testing.T) {
	l := Line{Chars: []Char{char("a", 0.9), char("b", 0.9), char("c", 0.4)}}
	got := l.Confidence()
	// avg = 0.7333, min = 0.4 -> (avg+min)/2 = 0.5667
	if got < 0.56 || got > 0.57 {
		t.Fatalf("line confidence = %v, want ~0.567", got)
	}
}

func TestQuoteInheritsCitedUncertainty(t *testing.T) {
	shaky := Block{
		ID:   "b1",
		Kind: BlockText,
		Lines: []Line{
			{Chars: []Char{char("a", 0.95), char("b", 0.40)}},
		},
	}
	clean := Block{
		ID:    "b2",
		Kind:  BlockQuote,
		Cites: []string{"b1"},
		Lines: []Line{
			{Chars: []Char{char("c", 0.99), char("d", 0.99)}},
		},
	}
	doc := &Document{Blocks: []Block{shaky, clean}}
	doc.Propagate()
	// The quote's own glyphs are clean, but it cites a shaky paragraph,
	// so its effective confidence must drop to the source's level.
	src := doc.Blocks[0].EffectiveConfidence
	quo := doc.Blocks[1].EffectiveConfidence
	if quo != src {
		t.Fatalf("quote effective = %v, want inherited %v", quo, src)
	}
	if quo >= 0.99 {
		t.Fatalf("quote should not keep its own clean confidence, got %v", quo)
	}
}

func TestLowConfidenceRegionsOrderedWorstFirst(t *testing.T) {
	mk := func(id string, conf float64) Block {
		return Block{ID: id, Kind: BlockText, Lines: []Line{
			{Chars: []Char{char(id+"-c", conf)}},
		}}
	}
	doc := &Document{Blocks: []Block{mk("high", 0.95), mk("low", 0.3), mk("mid", 0.6)}}
	doc.Propagate()
	regions := doc.LowConfidenceRegions(0.8)
	if len(regions) != 2 {
		t.Fatalf("got %d regions, want 2", len(regions))
	}
	if regions[0].ID != "low" || regions[1].ID != "mid" {
		t.Fatalf("order = %s,%s; want low,mid", regions[0].ID, regions[1].ID)
	}
}
