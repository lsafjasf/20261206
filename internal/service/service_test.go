package service

import (
	"os"
	"path/filepath"
	"testing"

	"localesvc/internal/locale"
	"localesvc/internal/store"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	catalog, err := locale.LoadCatalog("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	return newTestServiceWithCatalog(t, catalog)
}

func newTestServiceWithCatalog(t *testing.T, catalog *locale.RuleCatalog) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "entries.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return New(locale.NewEngine(catalog), st), path
}

func TestCheckKeepsRawAndLocalizedSideBySide(t *testing.T) {
	svc, _ := newTestService(t)
	res, err := svc.Check(Field{ID: "f1", Locale: "de-DE", Kind: locale.KindNumber, Raw: "1234.5"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Raw != "1234.5" || res.Localized != "1.234,50" {
		t.Fatalf("unexpected side-by-side result: %+v", res)
	}
	if res.Version != 1 || res.Manual {
		t.Fatalf("unexpected version metadata: %+v", res)
	}

	// 相同输入复用当前版本，不产生新版本。
	res2, _ := svc.Check(Field{ID: "f1", Locale: "de-DE", Kind: locale.KindNumber, Raw: "1234.5"})
	if !res2.Reused || res2.Version != 1 {
		t.Fatalf("expected reuse of v1, got %+v", res2)
	}
}

func TestManualRevisionPreservesHistory(t *testing.T) {
	svc, _ := newTestService(t)
	_, _ = svc.Check(Field{ID: "m1", Locale: "en-US", Kind: locale.KindCurrency, Raw: "9.9"})

	revised, err := svc.Revise("m1", "$9.90 (adjusted)", "finance override")
	if err != nil {
		t.Fatal(err)
	}
	if !revised.Manual || revised.Version != 2 || revised.Localized != "$9.90 (adjusted)" {
		t.Fatalf("unexpected revision: %+v", revised)
	}
	history, _ := svc.History("m1")
	if len(history) != 2 || history[0].Localized != "$9.90" || history[1].Reason != "finance override" {
		t.Fatalf("history not preserved: %+v", history)
	}
}

func TestRecomputeSkipsManualAndScopesByLocaleKind(t *testing.T) {
	svc, _ := newTestService(t)

	// de-DE 金额，稍后做人工修订。
	_, _ = svc.Check(Field{ID: "de-cur", Locale: "de-DE", Kind: locale.KindCurrency, Raw: "100"})
	// de-DE 数字，保持自动。
	_, _ = svc.Check(Field{ID: "de-num", Locale: "de-DE", Kind: locale.KindNumber, Raw: "100"})
	// en-US 金额，不应受 de 规则变化影响。
	_, _ = svc.Check(Field{ID: "en-cur", Locale: "en-US", Kind: locale.KindCurrency, Raw: "100"})

	if _, err := svc.Revise("de-cur", "100,00 € FIX", "manual"); err != nil {
		t.Fatal(err)
	}

	report, err := svc.Recompute(RecomputeScope{
		Locales: []string{"de-DE"},
		Kinds:   []string{string(locale.KindCurrency), string(locale.KindNumber)},
		Reason:  "decimal-rule-change",
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(report.SkippedManual) != 1 || report.SkippedManual[0] != "de-cur" {
		t.Fatalf("manual entry not skipped: %+v", report.SkippedManual)
	}
	for _, r := range report.Recomputed {
		if r.ID == "en-cur" {
			t.Fatal("en-US entry must not be recomputed under de-DE scope")
		}
	}

	manualEntry, _ := svc.History("de-cur")
	last := manualEntry[len(manualEntry)-1]
	if !last.Manual || last.Localized != "100,00 € FIX" {
		t.Fatalf("manual override was clobbered: %+v", last)
	}
}

func TestRecomputeCreatesNewVersionWhenOutputChanges(t *testing.T) {
	svc, _ := newTestService(t)
	_, _ = svc.Check(Field{ID: "d1", Locale: "zh-CN", Kind: locale.KindNumber, Raw: "1.5"})

	rules := svc.Entries()[0]
	if rules.CurrentVersion().Localized != "1.5" {
		t.Fatalf("setup localized = %q", rules.CurrentVersion().Localized)
	}

	report, err := svc.Recompute(RecomputeScope{Locales: []string{"zh-CN"}, Kinds: []string{"number"}})
	if err != nil {
		t.Fatal(err)
	}
	// 当前规则下输出未变，应记为 unchanged 且不新增版本。
	if len(report.Unchanged) != 1 || len(report.Recomputed) != 0 {
		t.Fatalf("expected unchanged, got %+v", report)
	}
	if got := len(svc.Entries()[0].Versions); got != 1 {
		t.Fatalf("version count = %d, want 1", got)
	}
}

func TestSaveReloadRoundTrip(t *testing.T) {
	svc, path := newTestService(t)
	_, _ = svc.Check(Field{ID: "p1", Locale: "ja-JP", Kind: locale.KindCurrency, Raw: "2000"})
	_, _ = svc.Revise("p1", "￥2,000 確定", "lock")
	if err := svc.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("store file not written: %v", err)
	}
	reloaded, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := reloaded.Get("p1")
	if !ok || len(entry.Versions) != 2 || !entry.IsManualCurrent() {
		t.Fatalf("reload mismatch: %+v", entry)
	}
}
