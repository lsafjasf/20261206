package locale

import "testing"

func TestParseTag(t *testing.T) {
	cases := map[string]string{
		"zh-CN": "zh-CN",
		"zh_CN": "zh-CN",
		"en":    "en",
		"DE-de": "de-DE",
	}
	for in, want := range cases {
		tag, err := ParseTag(in)
		if err != nil {
			t.Fatalf("ParseTag(%q) error: %v", in, err)
		}
		if got := tag.String(); got != want {
			t.Errorf("ParseTag(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := ParseTag("  "); err == nil {
		t.Error("empty tag should error")
	}
}

func TestFormatNumber(t *testing.T) {
	en, _ := LoadCatalog("../../testdata/rules/rules.json")
	zh, _ := en.Resolve(mustTag(t, "zh-CN"))
	de, _ := en.Resolve(mustTag(t, "de-DE"))

	cases := []struct {
		raw  string
		rule NumberRule
		want string
	}{
		{"1234567.891", zh.Number, "1,234,567.89"},
		{"1234.5", de.Number, "1.234,50"},
		{"-0.5", en.Rules["en-US"].Number, "-0.5"},
		{"2.345", zh.Number, "2.35"},
		{"100", de.Number, "100,00"},
		{"9999999999.123456", en.Rules["en-US"].Number, "9,999,999,999.123"},
	}
	for _, c := range cases {
		got, err := FormatNumber(c.raw, c.rule)
		if err != nil {
			t.Fatalf("FormatNumber(%q) error: %v", c.raw, err)
		}
		if got != c.want {
			t.Errorf("FormatNumber(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestFormatPercentAndCurrency(t *testing.T) {
	cat, err := LoadCatalog("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	en := cat.Rules["en-US"]
	de := cat.Rules["de-DE"]
	jp := cat.Rules["ja-JP"]

	if got, _ := FormatPercent("0.125", en.Number); got != "12.5%" {
		t.Errorf("en percent = %q, want 12.5%%", got)
	}
	if got, _ := FormatPercent("0.125", de.Number); got != "12,50 %" {
		t.Errorf("de percent = %q, want 12,50 %%", got)
	}
	if got, _ := FormatCurrency("1234.5", en.Currency); got != "$1,234.50" {
		t.Errorf("en currency = %q, want $1,234.50", got)
	}
	if got, _ := FormatCurrency("1234.5", de.Currency); got != "1.234,50 €" {
		t.Errorf("de currency = %q, want 1.234,50 €", got)
	}
	if got, _ := FormatCurrency("1234.5", jp.Currency); got != "￥1,235" {
		t.Errorf("jp currency = %q, want ￥1,235", got)
	}
}

func TestFormatDateZone(t *testing.T) {
	cat, _ := LoadCatalog("../../testdata/rules/rules.json")
	zh := cat.Rules["zh-CN"]
	en := cat.Rules["en-US"]

	raw := "2026-01-15T20:30:00Z"
	got, err := FormatDate(raw, zh.Date)
	if err != nil {
		t.Fatal(err)
	}
	if want := "2026年01月16日"; got != want {
		t.Errorf("zh date = %q, want %q", got, want)
	}
	got, _ = FormatDateTime(raw, en.Date)
	if want := "01/15/2026 03:30:00 PM"; got != want {
		t.Errorf("en datetime = %q, want %q", got, want)
	}
}

func TestResolveFallback(t *testing.T) {
	cat := &RuleCatalog{
		DefaultTag: "en",
		Rules: map[string]Rules{
			"en":    {Tag: "en"},
			"en-GB": {Tag: "en-GB"},
		},
	}
	r, err := cat.Resolve(mustTag(t, "en-AU"))
	if err != nil || r.Tag != "en" {
		t.Errorf("language fallback failed: %+v %v", r, err)
	}
	r, err = cat.Resolve(mustTag(t, "fr-FR"))
	if err != nil || r.Tag != "en" {
		t.Errorf("default fallback failed: %+v %v", r, err)
	}
	if r, err = cat.Resolve(mustTag(t, "en-GB")); err != nil || r.Tag != "en-GB" {
		t.Errorf("exact match failed: %+v %v", r, err)
	}
}

func mustTag(t *testing.T, s string) Tag {
	t.Helper()
	tag, err := ParseTag(s)
	if err != nil {
		t.Fatal(err)
	}
	return tag
}
