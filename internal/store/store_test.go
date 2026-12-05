package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type envelope struct {
	Seq int            `json:"seq"`
	Row map[string]int `json:"row"`
}

func TestAtomicWriteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	want := envelope{Seq: 7, Row: map[string]int{"a": 1, "b": 2}}
	if err := st.WriteJSONAtomic("clusters.json", want); err != nil {
		t.Fatalf("WriteJSONAtomic: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "clusters.json")); err != nil {
		t.Fatalf("target file missing: %v", err)
	}
	var got envelope
	if err := st.ReadJSON("clusters.json", &got); err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	if got.Seq != want.Seq || got.Row["a"] != 1 || got.Row["b"] != 2 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestReadMissingReturnsErrNotFound(t *testing.T) {
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var v envelope
	err = st.ReadJSON("nope.json", &v)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestAtomicWriteReplacesAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	st, _ := New(dir)
	for i := 0; i < 5; i++ {
		if err := st.WriteJSONAtomic("state.json", envelope{Seq: i}); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}
	var got envelope
	if err := st.ReadJSON("state.json", &got); err != nil {
		t.Fatal(err)
	}
	if got.Seq != 4 {
		t.Fatalf("expected final seq 4, got %d", got.Seq)
	}
}
