package docindex

import (
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func chap(id string, toc int, deps ...string) *Chapter {
	return &Chapter{ID: id, Title: id, TOCVersion: toc, DependsOn: deps, Source: "test"}
}

func TestSubmitAcceptsInOrder(t *testing.T) {
	ix := NewIndex()
	if err := ix.Submit(chap("a", 1), testNow); err != nil {
		t.Fatal(err)
	}
	if err := ix.Submit(chap("b", 1, "a"), testNow); err != nil {
		t.Fatal(err)
	}
	if ix.Chapters["b"].Position != 1 || ix.TOCVersion != 1 {
		t.Fatalf("unexpected index state: %+v", ix)
	}
}

func TestMissingChapterHeldWithFixChain(t *testing.T) {
	ix := NewIndex()
	if err := ix.Submit(chap("b", 1, "a"), testNow); err == nil {
		t.Fatal("expected hold for missing dependency")
	}
	if _, ok := ix.Chapters["b"]; ok {
		t.Fatal("held chapter must not enter the index at a wrong position")
	}
	if len(ix.Issues) != 1 || ix.Issues[0].FixChain[0] != "a" {
		t.Fatalf("expected fix chain [a], got %+v", ix.Issues)
	}
	if err := ix.Submit(chap("a", 1), testNow); err != nil {
		t.Fatal(err)
	}
	if got := ix.RetryHeld(testNow); len(got) != 1 || got[0] != "b" {
		t.Fatalf("expected retry to accept b, got %v", got)
	}
}

func TestStaleTOCVersionRejected(t *testing.T) {
	ix := NewIndex()
	if err := ix.Submit(chap("a", 3), testNow); err != nil {
		t.Fatal(err)
	}
	if err := ix.Submit(chap("b", 2), testNow); err == nil {
		t.Fatal("expected stale toc version to be held")
	}
	if ix.Held["b"].Status != StatusHeld {
		t.Fatalf("expected b held, got %+v", ix.Held["b"])
	}
}

func TestSelfReferenceRejected(t *testing.T) {
	ix := NewIndex()
	if err := ix.Submit(chap("a", 1, "a"), testNow); err == nil {
		t.Fatal("expected self reference to be held")
	}
}

func TestRechunkFailureKeepsOriginal(t *testing.T) {
	ix := NewIndex()
	ch := chap("a", 1)
	ch.Chunks = []Chunk{{ID: "a#0", ChapterID: "a", Start: 0, End: 10, Text: "0123456789"}}
	if err := ix.Submit(ch, testNow); err != nil {
		t.Fatal(err)
	}
	err := ix.Rechunk("a", func(*Chapter) ([]Chunk, error) {
		return nil, errBoom
	}, testNow)
	if err == nil {
		t.Fatal("expected rechunk error")
	}
	got := ix.Chapters["a"]
	if len(got.Chunks) != 1 || got.Chunks[0].Start != 0 || got.Chunks[0].End != 10 {
		t.Fatalf("original chunks and coordinates not preserved: %+v", got.Chunks)
	}
	if got.ProcState != "rechunk_kept_original" {
		t.Fatalf("unexpected proc state %q", got.ProcState)
	}
}

var errBoom = errorString("boom")

type errorString string

func (e errorString) Error() string { return string(e) }

func TestManualOrderValidatesDirection(t *testing.T) {
	ix := NewIndex()
	_ = ix.Submit(chap("a", 1), testNow)
	_ = ix.Submit(chap("b", 1, "a"), testNow)
	if err := ix.ApplyManualOrder([]string{"b", "a"}, testNow); err == nil {
		t.Fatal("expected direction violation")
	}
	if err := ix.ApplyManualOrder([]string{"a", "b"}, testNow); err != nil {
		t.Fatal(err)
	}
}
