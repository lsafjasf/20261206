package rewrite

import (
	"strings"
	"testing"
	"time"

	"dedupcluster/internal/model"
	"dedupcluster/internal/store"
)

func newTestMock(t *testing.T) *Mock {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	m, err := New(st, WithClock(func() time.Time { return clock }))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParaphraseRecordCarriesScopeStatusAndSource(t *testing.T) {
	m := newTestMock(t)
	rec, err := m.Rewrite(Request{
		SampleID: "wf-1", RequestID: "req-1", AgentID: "agent-demo",
		Text: "请帮我查询订单 10086 的物流状态", Lang: "zh", Perms: []string{"order:read"},
		Behavior: BehaviorParaphrase,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != model.RewriteReady {
		t.Fatalf("status = %q, want ready (%s)", rec.Status, rec.FailureReason)
	}
	if rec.RewrittenText == rec.OriginalText {
		t.Fatal("paraphrase did not change text")
	}
	if !rec.DiffScope.TextChanged || rec.DiffScope.LangChanged || rec.DiffScope.PermsChanged {
		t.Fatalf("unexpected diff scope: %+v", rec.DiffScope)
	}
	if !contains(rec.DiffScope.Dimensions, "wording") {
		t.Fatalf("dimensions = %v, want wording", rec.DiffScope.Dimensions)
	}
	if rec.DiffScope.Similarity < 0.4 {
		t.Fatalf("paraphrase similarity too low: %.3f", rec.DiffScope.Similarity)
	}
	if rec.Source.Kind != model.SourceMock || rec.Source.Ref != "local-rewrite-mock/v1" {
		t.Fatalf("bad source: %+v", rec.Source)
	}
	if rec.Source.ParentID != "wf-1" || rec.ParentSampleID != "wf-1" {
		t.Fatalf("lineage not preserved: %+v", rec.Source)
	}
	if rec.Source.AgentID != "agent-demo" || rec.Source.RequestID != "req-1" {
		t.Fatalf("actor/request not preserved: %+v", rec.Source)
	}
	if rec.ID != "rw-0001" {
		t.Fatalf("id = %q want rw-0001", rec.ID)
	}
}

func TestLangShiftRecordsLanguageAxis(t *testing.T) {
	m := newTestMock(t)
	rec, err := m.Rewrite(Request{
		SampleID: "seed-reset-zh", Text: "如何重置账户密码？", Lang: "zh",
		Perms: []string{"account:read"}, Behavior: BehaviorLangShift,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != model.RewriteReady {
		t.Fatalf("status=%s reason=%s", rec.Status, rec.FailureReason)
	}
	if containsHan(rec.RewrittenText) {
		t.Fatalf("translation still contains Han: %q", rec.RewrittenText)
	}
	if rec.RewrittenLang != "en" || !rec.DiffScope.LangChanged {
		t.Fatalf("language axis missing: lang=%q scope=%+v", rec.RewrittenLang, rec.DiffScope)
	}
	if !contains(rec.DiffScope.Dimensions, "language") {
		t.Fatalf("dimensions=%v want language", rec.DiffScope.Dimensions)
	}
}

func TestPermShiftIsolatesPermissionAxis(t *testing.T) {
	m := newTestMock(t)
	rec, err := m.Rewrite(Request{
		SampleID: "p-1", Text: "查询订单 10086 的物流状态", Lang: "zh",
		Perms: []string{"order:read"}, Behavior: BehaviorPermShift,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.RewrittenText != rec.OriginalText {
		t.Fatalf("perm shift must keep wording identical, got %q", rec.RewrittenText)
	}
	if !rec.DiffScope.PermsChanged || rec.DiffScope.TextChanged || rec.DiffScope.LangChanged {
		t.Fatalf("scope should be permissions-only: %+v", rec.DiffScope)
	}
	if !contains(rec.DiffScope.AddedPerms, "order:write") {
		t.Fatalf("addedPerms=%v want order:write", rec.DiffScope.AddedPerms)
	}
	if !contains(rec.DiffScope.Dimensions, "permissions") {
		t.Fatalf("dimensions=%v want permissions", rec.DiffScope.Dimensions)
	}
}

func TestExactAndFailStatuses(t *testing.T) {
	m := newTestMock(t)
	exact, err := m.Rewrite(Request{SampleID: "e", Text: "同一句文本", Lang: "zh", Behavior: BehaviorExact})
	if err != nil {
		t.Fatal(err)
	}
	if exact.Status != model.RewriteReady || exact.DiffScope.TextChanged || len(exact.DiffScope.Dimensions) != 0 {
		t.Fatalf("exact rewrite scope wrong: %+v", exact.DiffScope)
	}
	failed, err := m.Rewrite(Request{SampleID: "f", Text: "x", Behavior: BehaviorFail})
	if err != nil {
		t.Fatalf("fail behavior should be captured as record, not error: %v", err)
	}
	if failed.Status != model.RewriteFailed || failed.FailureReason == "" {
		t.Fatalf("failed record wrong: %+v", failed)
	}
}

func TestLedgerPersistsAndSequenceContinues(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m1, err := New(st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m1.Rewrite(Request{Text: "如何重置账户密码", Lang: "zh", Behavior: BehaviorParaphrase}); err != nil {
		t.Fatal(err)
	}
	if _, err := m1.Rewrite(Request{Text: "如何重置账户密码", Lang: "zh", Behavior: BehaviorParaphrase}); err != nil {
		t.Fatal(err)
	}
	m2, err := New(st)
	if err != nil {
		t.Fatal(err)
	}
	if got := m2.Records(); len(got) != 2 {
		t.Fatalf("reloaded records = %d, want 2", len(got))
	}
	rec, err := m2.Rewrite(Request{Text: "列出当前运行的服务", Lang: "zh", Behavior: BehaviorParaphrase})
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID != "rw-0003" {
		t.Fatalf("sequence did not continue: id=%s", rec.ID)
	}
}

func contains(list []string, want string) bool {
	for _, x := range list {
		if strings.EqualFold(x, want) {
			return true
		}
	}
	return false
}
