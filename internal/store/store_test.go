package store

import (
	"testing"
)

func TestSaveAndListSnapshots(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	payload := map[string]any{
		"snapshotId": "snap-test-0001",
		"status":     "answered",
		"receipts":   []any{map[string]any{"pageNum": 1.0}},
	}
	record, err := s.Save("snap-test-0001", payload)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if record.SnapshotID != "snap-test-0001" {
		t.Fatalf("record id = %q", record.SnapshotID)
	}

	loaded, err := s.Get("snap-test-0001")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(loaded.Payload) == "" || loaded.SavedAt == "" {
		t.Fatalf("loaded record incomplete: %+v", loaded)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].SnapshotID != "snap-test-0001" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func TestNextIDIsUnique(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	first := s.NextID()
	second := s.NextID()
	if first == second {
		t.Fatalf("snapshot ids must be unique: %s", first)
	}
}
