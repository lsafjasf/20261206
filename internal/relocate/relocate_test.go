package relocate

import (
	"testing"

	"slideqa/internal/deck"
	"slideqa/internal/index"
)

func loadRegistry(t *testing.T) *deck.Registry {
	t.Helper()
	registry, err := deck.LoadDir("../../mockdata")
	if err != nil {
		t.Fatalf("load mock decks: %v", err)
	}
	return registry
}

func TestRelocateMovesPageNumberAndFigureRegion(t *testing.T) {
	relocator := New(loadRegistry(t))
	result, err := relocator.Relocate(Request{
		DeckID:      "q3-review",
		FromVersion: "v1",
		ToVersion:   "v2",
		OldPageID:   "p1-overview",
		OldPageNum:  1,
		OldSources: []index.SourceRef{
			{
				Channel: index.ChannelFigure,
				DeckID:  "q3-review",
				Version: "v1",
				PageID:  "p1-overview",
				PageNum: 1,
				ShapeID: "fig-1",
				Region:  &deck.Rect{X: 72, Y: 120, Width: 320, Height: 200},
				Excerpt: "柱状图显示 Q3 营收 1200 万元，高于 Q2 的 1050 万元。",
			},
		},
	})
	if err != nil {
		t.Fatalf("relocate: %v", err)
	}
	if !result.PageMoved || result.NewPageNum != 2 {
		t.Errorf("page should move from 1 to 2, got moved=%v num=%d", result.PageMoved, result.NewPageNum)
	}
	if result.Status != StatusRelocatedDrifted {
		t.Fatalf("status = %s, want region drift", result.Status)
	}
	check := result.Checks[0]
	if !check.RegionMoved || check.New == nil || check.New.Region.X != 110 {
		t.Errorf("new region not re-verified: %+v", check)
	}
}

func TestRelocateDetectsChangedNotes(t *testing.T) {
	relocator := New(loadRegistry(t))
	result, err := relocator.Relocate(Request{
		DeckID:      "q3-review",
		FromVersion: "v1",
		ToVersion:   "v2",
		OldPageID:   "p2-users",
		OldPageNum:  2,
		OldSources: []index.SourceRef{
			{
				Channel: index.ChannelNotes,
				DeckID:  "q3-review",
				Version: "v1",
				PageID:  "p2-users",
				PageNum: 2,
				Excerpt: "讲稿备注：月活 86 万，本季度新增 9 万。",
			},
		},
	})
	if err != nil {
		t.Fatalf("relocate: %v", err)
	}
	if result.NewPageNum != 3 || !result.PageMoved {
		t.Errorf("p2 should move to page 3, got num=%d moved=%v", result.NewPageNum, result.PageMoved)
	}
	if result.Status != StatusContentChanged {
		t.Fatalf("status = %s, want content_changed", result.Status)
	}
	if result.Checks[0].New == nil || result.Checks[0].New.PageNum != 3 {
		t.Errorf("new notes reference should carry the re-checked page number: %+v", result.Checks[0])
	}
}

func TestRelocateUnchangedReferenceVerifies(t *testing.T) {
	relocator := New(loadRegistry(t))
	result, err := relocator.Relocate(Request{
		DeckID:      "q3-review",
		FromVersion: "v1",
		ToVersion:   "v2",
		OldPageID:   "p5-roadmap",
		OldPageNum:  5,
		OldSources: []index.SourceRef{
			{
				Channel: index.ChannelNotes,
				DeckID:  "q3-review",
				Version: "v1",
				PageID:  "p5-roadmap",
				PageNum: 5,
				Excerpt: "收尾：强调移动端 2.0 提前到 10 月。",
			},
		},
	})
	if err != nil {
		t.Fatalf("relocate: %v", err)
	}
	if result.PageMoved {
		t.Errorf("p5 stays on page 5")
	}
	if result.Status != StatusRelocatedVerified {
		t.Fatalf("status = %s, want verified", result.Status)
	}
}

func TestRelocateMissingNotesStaysUninferable(t *testing.T) {
	relocator := New(loadRegistry(t))
	result, err := relocator.Relocate(Request{
		DeckID:      "q3-review",
		FromVersion: "v1",
		ToVersion:   "v2",
		OldPageID:   "p4-compliance",
		OldPageNum:  4,
		OldSources: []index.SourceRef{
			{Channel: index.ChannelNotes, DeckID: "q3-review", Version: "v1",
				PageID: "p4-compliance", PageNum: 4, Excerpt: "旧讲稿片段"},
		},
	})
	if err != nil {
		t.Fatalf("relocate: %v", err)
	}
	if result.Checks[0].Status != StatusMissing {
		t.Fatalf("status = %s, want missing", result.Checks[0].Status)
	}
	if result.Status != StatusMissing {
		t.Fatalf("aggregate status = %s, want missing", result.Status)
	}
}
