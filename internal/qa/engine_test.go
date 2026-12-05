package qa

import (
	"strings"
	"testing"

	"slideqa/internal/deck"
	"slideqa/internal/index"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	registry, err := deck.LoadDir("../../mockdata")
	if err != nil {
		t.Fatalf("load mock decks: %v", err)
	}
	return NewEngine(index.Build(registry), registry)
}

func TestAskUsesAllThreeChannelsWithReceipt(t *testing.T) {
	engine := newTestEngine(t)
	resp, err := engine.Ask(AskRequest{
		DeckID:   "q3-review",
		Version:  "v1",
		Question: "Q3 营收是多少？请结合讲稿和图表说明",
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if resp.Status != StatusAnswered {
		t.Fatalf("status = %s, want answered (reason: %s)", resp.Status, resp.Reason)
	}
	if len(resp.Receipts) == 0 {
		t.Fatal("expected at least one receipt")
	}
	receipt := resp.Receipts[0]
	if receipt.PageID != "p1-overview" || receipt.PageNum != 1 {
		t.Errorf("receipt page = %s/%d", receipt.PageID, receipt.PageNum)
	}
	for _, channel := range []string{index.ChannelBody, index.ChannelNotes, index.ChannelFigure} {
		if !receipt.Coverage[channel] {
			t.Errorf("receipt missing channel coverage %s", channel)
		}
	}
	var hasRegion bool
	for _, ref := range receipt.Sources {
		if ref.Channel == index.ChannelFigure && ref.Region != nil {
			hasRegion = true
		}
	}
	if !hasRegion {
		t.Errorf("figure source must include graphic region: %+v", receipt.Sources)
	}
	if len(resp.SourceMapping) == 0 {
		t.Errorf("answer snapshot must include source mapping")
	}
}

func TestAskFlagsSamePageConflict(t *testing.T) {
	engine := newTestEngine(t)
	resp, err := engine.Ask(AskRequest{
		DeckID:   "q3-review",
		Version:  "v1",
		Question: "NPS 到底是多少？",
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if resp.Status != StatusConflict {
		t.Fatalf("status = %s, want conflict", resp.Status)
	}
	var conflictReceipt *Receipt
	for i := range resp.Receipts {
		if resp.Receipts[i].PageID == "p3-nps" {
			conflictReceipt = &resp.Receipts[i]
		}
	}
	if conflictReceipt == nil {
		t.Fatal("p3-nps receipt missing")
	}
	if conflictReceipt.Status != StatusConflict || len(conflictReceipt.Conflicts) == 0 {
		t.Errorf("receipt should carry conflict detail: %+v", conflictReceipt)
	}
	if !strings.Contains(resp.Answer, "冲突") {
		t.Errorf("answer text should surface the conflict: %s", resp.Answer)
	}
}

func TestAskMissingNotesNeverGuessesFromImage(t *testing.T) {
	engine := newTestEngine(t)
	resp, err := engine.Ask(AskRequest{
		DeckID:   "q3-review",
		Version:  "v1",
		Question: "合规审计的讲稿里说了什么？",
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if resp.Status != StatusInsufficientEvidence {
		t.Fatalf("status = %s, want insufficient_evidence", resp.Status)
	}
	if !strings.Contains(resp.Reason, "notes") {
		t.Errorf("reason should mention notes: %s", resp.Reason)
	}
	joinedWarnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "missing") {
		t.Errorf("expected missing-notes warning, got %v", resp.Warnings)
	}
	if strings.Contains(resp.Answer, "fig-4") {
		t.Errorf("answer must not cite the captionless image: %s", resp.Answer)
	}
}

func TestAskCaptionlessFigureWarning(t *testing.T) {
	engine := newTestEngine(t)
	resp, err := engine.Ask(AskRequest{
		DeckID:   "q3-review",
		Version:  "v1",
		Question: "合规风险页的流程图和图表说明有哪些？",
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	joinedWarnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "captionless") {
		t.Errorf("expected captionless graphic warning, got %v", resp.Warnings)
	}
	for _, receipt := range resp.Receipts {
		for _, ref := range receipt.Sources {
			if ref.ShapeID == "fig-4" {
				t.Errorf("captionless fig-4 must never appear as a source")
			}
		}
	}
}

func TestAskUnknownVersionErrors(t *testing.T) {
	engine := newTestEngine(t)
	if _, err := engine.Ask(AskRequest{
		DeckID:   "q3-review",
		Version:  "v9",
		Question: "营收",
	}); err == nil {
		t.Fatal("expected error for unknown version")
	}
}
