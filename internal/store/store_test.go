package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"incidentkb/internal/incident"
)

func TestReceiptRoundTrip(t *testing.T) {
	dir := t.TempDir()
	casesPath := filepath.Join(dir, "cases.json")
	if err := os.WriteFile(casesPath, []byte(`[
		{"id":"C1","service":"svc","service_version":"1.0.0","interface":"i1",
		 "occurred_at":"2026-01-01T00:00:00Z","symptoms":[{"code":"S1"}],
		 "root_cause":{"summary":"rc","confirmed":true},
		 "source":{"uri":"u","hash":"h","retrieved_at":"2026-01-02T00:00:00Z"}}
	]`), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := NewFileStore(filepath.Join(dir, "run"), casesPath)
	cases, err := fs.LoadCases()
	if err != nil || len(cases) != 1 || cases[0].ID != "C1" {
		t.Fatalf("案例库读取异常: %v %+v", err, cases)
	}

	rc := incident.Receipt{
		ID: "rcpt-1",
		Result: incident.SearchResult{
			EventID:     "EVT-9",
			GeneratedAt: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC),
			Evidence:    incident.EvidenceGate{Confidence: "low"},
		},
		AnalysisNotes: "备注：等待补日志",
		CreatedAt:     time.Now().UTC(),
	}
	if err := fs.SaveReceipt(rc); err != nil {
		t.Fatalf("保存回执失败: %v", err)
	}
	got, err := fs.ReadReceipt("rcpt-1")
	if err != nil {
		t.Fatalf("读取回执失败: %v", err)
	}
	if got.AnalysisNotes != rc.AnalysisNotes || got.Result.EventID != "EVT-9" {
		t.Errorf("回执内容不一致: %+v", got)
	}

	ids, err := fs.ListReceipts()
	if err != nil || len(ids) != 1 || ids[0] != "rcpt-1" {
		t.Errorf("回执列表异常: %v %v", ids, err)
	}
}

func TestMismatchAppend(t *testing.T) {
	dir := t.TempDir()
	fs := NewFileStore(dir, filepath.Join(dir, "unused.json"))

	if err := fs.SaveMismatch(incident.MismatchFlag{ID: "mm-1", CaseID: "C1", Reason: "版本不符"}); err != nil {
		t.Fatal(err)
	}
	if err := fs.SaveMismatch(incident.MismatchFlag{ID: "mm-2", CaseID: "C2", Reason: "症状不符"}); err != nil {
		t.Fatal(err)
	}
	flags, err := fs.ListMismatches()
	if err != nil || len(flags) != 2 {
		t.Fatalf("误匹配标记异常: %v %v", flags, err)
	}
	if flags[0].ID != "mm-1" || flags[1].CaseID != "C2" {
		t.Errorf("标记顺序或内容错误: %+v", flags)
	}
}

func TestReadMissingReceipt(t *testing.T) {
	fs := NewFileStore(t.TempDir(), "unused")
	if _, err := fs.ReadReceipt("nope"); err == nil {
		t.Error("读取不存在的回执应当返回错误")
	}
}
