package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewgate/internal/model"
	"reviewgate/internal/store"
)

func TestModeForRole(t *testing.T) {
	cases := []struct {
		role string
		want os.FileMode
	}{
		{"owner", 0o600},
		{"admin", 0o600},
		{"reviewer", 0o640},
		{"auditor", 0o640},
		{"viewer", 0o644},
	}
	for _, tc := range cases {
		got, err := store.ModeForRole(tc.role)
		if err != nil {
			t.Fatalf("%s: %v", tc.role, err)
		}
		if got != tc.want {
			t.Fatalf("%s mode = %04o, want %04o", tc.role, got, tc.want)
		}
	}
	if _, err := store.ModeForRole("intruder"); !errors.Is(err, store.ErrUnknownRole) {
		t.Fatalf("unknown role err = %v", err)
	}
}

func TestWriteArchiveAppliesOwnerMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.json")
	archive := model.Archive{Schema: "reviewgate-archive/v1", Access: model.Access{Actor: "owner"}}
	access, err := store.WriteArchive(path, &archive, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if access.FileMode != "0600" || access.PreservedExistingMode {
		t.Fatalf("access = %+v", access)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %04o", info.Mode().Perm())
	}
}

func TestWriteArchivePreservesStricterMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	archive := model.Archive{Schema: "reviewgate-archive/v1", Access: model.Access{Actor: "owner"}}
	access, err := store.WriteArchive(path, &archive, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if !access.PreservedExistingMode || access.FileMode != "0400" {
		t.Fatalf("access = %+v", access)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o400 {
		t.Fatalf("file mode = %04o", info.Mode().Perm())
	}
}

func TestWriteArchiveTightensBroaderMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := model.Archive{Schema: "reviewgate-archive/v1", Access: model.Access{Actor: "owner"}}
	access, err := store.WriteArchive(path, &archive, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if access.PreservedExistingMode || access.FileMode != "0600" {
		t.Fatalf("access = %+v", access)
	}
}

func TestWriteJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	if err := store.WriteJSONL(path, []any{map[string]int{"n": 1}, map[string]int{"n": 2}}, 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1; lines != 2 {
		t.Fatalf("lines = %d", lines)
	}
}
