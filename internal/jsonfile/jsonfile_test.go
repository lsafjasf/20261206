package jsonfile

import (
	"path/filepath"
	"testing"
)

type payload struct {
	Name string `json:"name"`
	V    int    `json:"v"`
}

func TestWriteAndReadJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "file.json")
	want := payload{Name: "snapshot", V: 7}
	if err := WriteJSON(path, want); err != nil {
		t.Fatalf("write: %v", err)
	}
	var got payload
	found, err := ReadJSON(path, &got)
	if err != nil || !found {
		t.Fatalf("read found=%v err=%v", found, err)
	}
	if got != want {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestReadJSONMissing(t *testing.T) {
	var got payload
	found, err := ReadJSON(filepath.Join(t.TempDir(), "missing.json"), &got)
	if err != nil || found {
		t.Fatalf("missing file: found=%v err=%v", found, err)
	}
}

func TestJSONLAppendAndRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lines.jsonl")
	if err := AppendJSONL(path, payload{Name: "a", V: 1}); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := AppendJSONL(path, payload{Name: "b", V: 2}); err != nil {
		t.Fatalf("append 2: %v", err)
	}
	got, err := ReadJSONL[payload](path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 2 || got[0].Name != "a" || got[1].V != 2 {
		t.Fatalf("jsonl mismatch: %+v", got)
	}
}

func TestReadJSONLMissingReturnsEmpty(t *testing.T) {
	got, err := ReadJSONL[payload](filepath.Join(t.TempDir(), "missing.jsonl"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
