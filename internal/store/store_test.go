package store

import (
	"os"
	"path/filepath"
	"testing"
)

type sampleDoc struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

func TestWriteAndReadAtomic(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	doc := sampleDoc{Name: "batch-1", Value: 7}
	if err := s.Write("sample.json", doc); err != nil {
		t.Fatal(err)
	}
	var got sampleDoc
	if err := s.Read("sample.json", &got); err != nil {
		t.Fatal(err)
	}
	if got != doc {
		t.Fatalf("round trip = %+v", got)
	}
	if !s.Exists("sample.json") {
		t.Fatal("exists check failed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" || e.Name()[0] == '.' {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
	infos, err := s.ListJSON()
	if err != nil || len(infos) != 1 || len(infos[0].SHA256) != 64 {
		t.Fatalf("ListJSON = %+v err=%v", infos, err)
	}
}

func TestNewRejectsEmptyDir(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Fatal("expected error for empty dir")
	}
}
