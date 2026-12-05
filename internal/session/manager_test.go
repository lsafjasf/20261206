package session

import (
	"os"
	"path/filepath"
	"testing"

	"csvimport/internal/model"
)

func writeGBKFixture(t *testing.T, dir string) string {
	t.Helper()
	raw := []byte{
		0xb1, 0xe0, 0xba, 0xc5, 0x2c, 0xbf, 0xcd, 0xbb, 0xa7, 0x2c, 0xbd, 0xf0, 0xb6, 0xee, 0x0a,
		'1', ',', 0xd5, 0xc5, 0xc8, 0xfd, ',', '1', '0', 0x0a,
		'2', ',', 0xc0, 0xee, 0xcb, 0xc4, ',', '2', '0', ',', 'e', 'x', 't', 'r', 'a', 0x0a,
	}
	path := filepath.Join(dir, "sample_gbk.csv")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	base := t.TempDir()
	mockDir := filepath.Join(base, "mock")
	if err := os.MkdirAll(mockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeGBKFixture(t, mockDir)
	m, err := NewManager(filepath.Join(base, "archive"), mockDir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateDetectsGBKAndQuarantines(t *testing.T) {
	m := newTestManager(t)
	s, err := m.Create("sample_gbk.csv")
	if err != nil {
		t.Fatal(err)
	}
	if s.Evidence.Encoding != model.EncGBK {
		t.Fatalf("encoding = %s", s.Evidence.Encoding)
	}
	if s.Preview.Header[0] != "编号" {
		t.Fatalf("header = %v", s.Preview.Header)
	}
	if s.Preview.BadRowCount != 1 {
		t.Fatalf("bad rows = %d", s.Preview.BadRowCount)
	}
	bad, err := m.BadRows(s.ID)
	if err != nil || len(bad) != 1 {
		t.Fatalf("bad rows archive: %v %v", bad, err)
	}
}

func TestReparseCheckpointsAndStaleness(t *testing.T) {
	m := newTestManager(t)
	s, _ := m.Create("sample_gbk.csv")

	s, err := m.Reparse(s.ID, model.EncUTF8, ',', "try utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if s.PreviewVersion != 2 || len(s.Checkpoints) != 2 {
		t.Fatalf("version=%d checkpoints=%d", s.PreviewVersion, len(s.Checkpoints))
	}
	if !s.Checkpoints[0].Stale || s.Checkpoints[1].Stale {
		t.Fatalf("stale flags wrong: %+v", s.Checkpoints)
	}

	s, err = m.Reparse(s.ID, model.EncGBK, ',', "back to gbk")
	if err != nil {
		t.Fatal(err)
	}
	if s.Preview.Header[0] != "编号" {
		t.Fatalf("header = %v", s.Preview.Header)
	}
	// Reload from disk to prove the JSON archive holds the full trail.
	reloaded, err := m.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Checkpoints) != 3 || len(reloaded.Confirmations) != 2 {
		t.Fatalf("archived trail: cp=%d confirm=%d",
			len(reloaded.Checkpoints), len(reloaded.Confirmations))
	}
}

func TestColumnMappingOnlyTouchesOneColumn(t *testing.T) {
	m := newTestManager(t)
	s, _ := m.Create("sample_gbk.csv")
	before := s.Columns[0].Version

	s, err := m.MapColumn(s.ID, 1, "customer")
	if err != nil {
		t.Fatal(err)
	}
	if s.Columns[0].Version != before {
		t.Fatal("unrelated column version changed")
	}
	if s.Columns[1].Version <= before ||
		s.Columns[1].ProcessStatus != model.ProcessMapped ||
		s.Columns[1].State != model.ColumnStateStale {
		t.Fatalf("mapped column wrong: %+v", s.Columns[1])
	}

	s, err = m.ConfirmColumn(s.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.Columns[1].ProcessStatus != model.ProcessConfirmed ||
		s.Columns[1].State != model.ColumnStateActive {
		t.Fatalf("confirmed column wrong: %+v", s.Columns[1])
	}
}

func TestApprovalFreezesSession(t *testing.T) {
	m := newTestManager(t)
	s, _ := m.Create("sample_gbk.csv")
	s, err := m.Approve(s.ID, "alice", "ok")
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != model.StatusApproved {
		t.Fatalf("status = %s", s.Status)
	}
	if _, err := m.Reparse(s.ID, model.EncGBK, ',', "late change"); err != ErrAlreadyDecided {
		t.Fatalf("reparse after approval err = %v", err)
	}
}

func TestHeaderChangeOnlyInvalidatesAffectedColumn(t *testing.T) {
	m := newTestManager(t)
	s, _ := m.Create("sample_gbk.csv")
	// Map and confirm column 1 first.
	s, _ = m.MapColumn(s.ID, 1, "customer")
	s, _ = m.ConfirmColumn(s.ID, 1)

	// Rebuild columns with a changed header at index 0; column 1 is unchanged.
	merged := mergeColumns(s.Columns, []string{"新编号", "客户", "金额"}, s.PreviewVersion+1, s.UpdatedAt)
	if merged[1].MappedField != "customer" || merged[1].ProcessStatus != model.ProcessConfirmed {
		t.Fatalf("unchanged column lost mapping: %+v", merged[1])
	}
	if merged[0].State != model.ColumnStateStale || merged[0].ProcessStatus != model.ProcessPending {
		t.Fatalf("changed column not stale: %+v", merged[0])
	}
}
