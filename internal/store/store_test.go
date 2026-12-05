package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ocrsvc/internal/model"
	"ocrsvc/internal/ocr"
)

var (
	reviewer = User{Name: "rui", Role: RoleReviewer}
	operator = User{Name: "ops", Role: RoleOperator}
	viewer   = User{Name: "vic", Role: RoleViewer}
)

// newDoc stores one recognized "ambiguous" document and returns it.
func newDoc(t *testing.T, s *Store) *model.Document {
	t.Helper()
	eng, err := ocr.NewMock("v1")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := eng.Recognize("ambiguous")
	if err != nil {
		t.Fatal(err)
	}
	doc.RecognizerVersion = eng.Version()
	s.Put(doc)
	return doc
}

// lowChar finds a low-confidence character in the document.
func lowChar(t *testing.T, d *model.Document) model.Char {
	t.Helper()
	for _, b := range d.Blocks {
		for _, l := range b.Lines {
			for _, c := range l.Chars {
				if c.Confidence < 0.5 {
					return c
				}
			}
		}
	}
	t.Fatal("no low-confidence char found")
	return model.Char{}
}

func TestCorrectValidatesAndConfirms(t *testing.T) {
	s := New(t.TempDir())
	doc := newDoc(t, s)
	target := lowChar(t, doc)

	c, err := s.Correct(reviewer, Correction{
		DocID:             doc.ID,
		CharID:            target.ID,
		NewText:           "0",
		Box:               target.Box,
		RecognizerVersion: "mock-v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.OldText == "" || c.Author != "rui" {
		t.Fatalf("correction metadata missing: %+v", c)
	}
	got, _ := s.Get(viewer, doc.ID)
	ch, err := got.FindChar(target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Confirmed || ch.Text != "0" || ch.Confidence != 1 {
		t.Fatalf("char not confirmed: %+v", ch)
	}
	if got.Version != 2 || got.Status != model.StatusCorrected {
		t.Fatalf("version=%d status=%s, want 2/corrected", got.Version, got.Status)
	}
}

func TestCorrectRejectsStaleVersionAndBadBox(t *testing.T) {
	s := New(t.TempDir())
	doc := newDoc(t, s)
	target := lowChar(t, doc)

	_, err := s.Correct(reviewer, Correction{
		DocID: doc.ID, CharID: target.ID, NewText: "0",
		Box: target.Box, RecognizerVersion: "mock-v9",
	})
	if err == nil {
		t.Fatal("stale recognizer version accepted")
	}

	far := model.Box{X: target.Box.X + 10000, Y: target.Box.Y, W: 5, H: 5}
	_, err = s.Correct(reviewer, Correction{
		DocID: doc.ID, CharID: target.ID, NewText: "0",
		Box: far, RecognizerVersion: "mock-v1",
	})
	if err == nil {
		t.Fatal("non-intersecting box accepted")
	}
}

func TestCorrectRequiresPermission(t *testing.T) {
	s := New(t.TempDir())
	doc := newDoc(t, s)
	target := lowChar(t, doc)
	_, err := s.Correct(viewer, Correction{
		DocID: doc.ID, CharID: target.ID, NewText: "0",
		Box: target.Box, RecognizerVersion: "mock-v1",
	})
	if err != ErrForbidden {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

func TestReRecognizePreservesConfirmedValues(t *testing.T) {
	s := New(t.TempDir())
	doc := newDoc(t, s)
	target := lowChar(t, doc)

	// Human confirms the ambiguous glyph as "0".
	if _, err := s.Correct(reviewer, Correction{
		DocID: doc.ID, CharID: target.ID, NewText: "0",
		Box: target.Box, RecognizerVersion: "mock-v1",
	}); err != nil {
		t.Fatal(err)
	}

	v2, err := ocr.NewMock("v2")
	if err != nil {
		t.Fatal(err)
	}
	updated, preserved, err := s.ReRecognize(operator, doc.ID, v2)
	if err != nil {
		t.Fatal(err)
	}
	if updated == 0 {
		t.Fatal("re-recognition updated nothing; mock v2 should improve glyphs")
	}
	if preserved != 1 {
		t.Fatalf("preserved = %d, want 1", preserved)
	}

	got, _ := s.Get(viewer, doc.ID)
	ch, _ := got.FindChar(target.ID)
	if ch.Text != "0" || !ch.Confirmed {
		t.Fatalf("confirmed value overwritten: %+v", ch)
	}
	if got.RecognizerVersion != "mock-v2" {
		t.Fatalf("recognizer version = %s, want mock-v2", got.RecognizerVersion)
	}
	// Every mutation is archived: v1 initial, correction, re-recognition.
	hist, _ := s.History(viewer, doc.ID)
	if len(hist) != 3 {
		t.Fatalf("history has %d versions, want 3", len(hist))
	}
}

func TestDeliverWritesJSONFile(t *testing.T) {
	outbox := t.TempDir()
	s := New(outbox)
	doc := newDoc(t, s)
	target := lowChar(t, doc)
	if _, err := s.Correct(reviewer, Correction{
		DocID: doc.ID, CharID: target.ID, NewText: "0",
		Box: target.Box, RecognizerVersion: "mock-v1",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Deliver(operator, doc.ID); err != ErrForbidden {
		t.Fatalf("operator delivered, want ErrForbidden, got %v", err)
	}
	path, err := s.Deliver(reviewer, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != outbox {
		t.Fatalf("delivered outside outbox: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload Delivery
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Document.ID != doc.ID || len(payload.Corrections) != 1 {
		t.Fatalf("bad delivery payload: %+v", payload)
	}
	got, _ := s.Get(viewer, doc.ID)
	if got.Status != model.StatusDelivered {
		t.Fatalf("status = %s, want delivered", got.Status)
	}
}
