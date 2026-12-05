package index

import (
	"testing"

	"slideqa/internal/deck"
)

func loadTestRegistry(t *testing.T) *deck.Registry {
	t.Helper()
	registry, err := deck.LoadDir("../../mockdata")
	if err != nil {
		t.Fatalf("load mock decks: %v", err)
	}
	return registry
}

func TestBuildIndexesAllThreeChannels(t *testing.T) {
	idx := Build(loadTestRegistry(t))
	vi, err := idx.Version("q3-review", "v1")
	if err != nil {
		t.Fatalf("version lookup: %v", err)
	}
	pi, err := vi.LookupPage("p1-overview")
	if err != nil {
		t.Fatalf("page lookup: %v", err)
	}

	for _, channel := range []string{ChannelBody, ChannelNotes, ChannelFigure} {
		if !pi.ChannelPresent[channel] {
			t.Errorf("page %s missing channel %s", pi.PageID, channel)
		}
	}
	for _, ev := range pi.Evidence {
		if ev.Source.Channel == ChannelFigure && ev.Source.Region == nil {
			t.Errorf("figure evidence must carry a graphic region: %+v", ev.Source)
		}
	}
}

func TestMissingNotesAndCaptionlessShapeAreNotIndexed(t *testing.T) {
	idx := Build(loadTestRegistry(t))
	vi, err := idx.Version("q3-review", "v1")
	if err != nil {
		t.Fatalf("version lookup: %v", err)
	}
	pi, err := vi.LookupPage("p4-compliance")
	if err != nil {
		t.Fatalf("page lookup: %v", err)
	}
	if !pi.NotesMissing {
		t.Errorf("p4 notes should be marked missing")
	}
	if pi.ChannelPresent[ChannelNotes] {
		t.Errorf("missing notes must not produce notes evidence")
	}
	for _, ev := range pi.Evidence {
		if ev.Source.ShapeID == "fig-4" {
			t.Errorf("captionless shape fig-4 must never be indexed as evidence")
		}
	}
}

func TestSamePageConflictAcrossChannels(t *testing.T) {
	idx := Build(loadTestRegistry(t))
	vi, err := idx.Version("q3-review", "v1")
	if err != nil {
		t.Fatalf("version lookup: %v", err)
	}
	pi, err := vi.LookupPage("p3-nps")
	if err != nil {
		t.Fatalf("page lookup: %v", err)
	}
	if len(pi.Conflicts) != 1 {
		t.Fatalf("want 1 NPS conflict, got %d: %+v", len(pi.Conflicts), pi.Conflicts)
	}
	conflict := pi.Conflicts[0]
	if conflict.Subject != "NPS" {
		t.Errorf("conflict subject = %q, want NPS", conflict.Subject)
	}
	wantValues := map[string]bool{"41": true, "38": true, "45": true}
	if len(conflict.Values) != len(wantValues) {
		t.Fatalf("conflict values = %v", conflict.Values)
	}
	for _, value := range conflict.Values {
		if !wantValues[value] {
			t.Errorf("unexpected conflict value %q", value)
		}
	}
	channels := map[string]bool{}
	for _, ref := range conflict.Sources {
		channels[ref.Channel] = true
	}
	for _, channel := range []string{ChannelBody, ChannelNotes, ChannelFigure} {
		if !channels[channel] {
			t.Errorf("conflict should include %s source", channel)
		}
	}
}

func TestSearchRanksBestPageFirst(t *testing.T) {
	idx := Build(loadTestRegistry(t))
	vi, err := idx.Version("q3-review", "v1")
	if err != nil {
		t.Fatalf("version lookup: %v", err)
	}
	matches := vi.Search(Tokenize("NPS 是多少"))
	if len(matches) == 0 {
		t.Fatal("expected NPS matches")
	}
	if matches[0].PageID != "p3-nps" {
		t.Errorf("top match = %s, want p3-nps", matches[0].PageID)
	}
}

func TestTokenizeChineseAndNumbers(t *testing.T) {
	tokens := Tokenize("Q3 营收 1200 万元")
	for _, want := range []string{"q3", "1200", "营收", "万元", "万元"} {
		if _, ok := tokens[want]; !ok {
			t.Errorf("token %q missing from %v", want, tokens)
		}
	}
}
