package service

import (
	"testing"

	"localesvc/internal/locale"
)

// 模拟区域规则变化：替换引擎目录后，只有受影响字段产生新版本。
func TestRuleChangeRecomputesOnlyAffectedFields(t *testing.T) {
	catalog, err := locale.LoadCatalog("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := newTestServiceWithCatalog(t, catalog)

	_, _ = svc.Check(Field{ID: "num", Locale: "zh-CN", Kind: locale.KindNumber, Raw: "1.5"})
	_, _ = svc.Check(Field{ID: "cur", Locale: "zh-CN", Kind: locale.KindCurrency, Raw: "1.5"})

	changed := *catalog
	rules := changed.Rules["zh-CN"]
	rules.Number.MaxFractionDigits = 0
	rules.Number.MinFractionDigits = 0
	changed.Rules["zh-CN"] = rules
	svc.engine = locale.NewEngine(&changed)

	report, err := svc.Recompute(RecomputeScope{
		Locales: []string{"zh-CN"},
		Kinds:   []string{string(locale.KindNumber)},
		Reason:  "fraction-policy-change",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Recomputed) != 1 || report.Recomputed[0].ID != "num" {
		t.Fatalf("only num should recompute, got %+v", report)
	}

	numEntry, _ := svc.History("num")
	if len(numEntry) != 2 || numEntry[1].Localized != "2" || numEntry[1].Reason != "fraction-policy-change" {
		t.Fatalf("unexpected new number version: %+v", numEntry)
	}
	curEntry, _ := svc.History("cur")
	if len(curEntry) != 1 {
		t.Fatalf("currency entry must stay untouched, got %d versions", len(curEntry))
	}
}
