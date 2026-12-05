package replay

import (
	"testing"

	"localesvc/internal/locale"
)

func TestReplaySuitePasses(t *testing.T) {
	catalog, err := locale.LoadCatalog("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	suite, err := LoadSuite("../../testdata/replay/samples.json")
	if err != nil {
		t.Fatal(err)
	}
	runner := NewRunner(locale.NewEngine(catalog))

	result, err := runner.Run(suite, "billing-ui", "RUN-20261206-001")
	if err != nil {
		t.Fatalf("replay run error: %v", err)
	}
	if !result.Pass {
		for _, r := range result.Results {
			if !r.Pass {
				t.Errorf("sample %s failed: %s", r.Name, r.Detail)
			}
		}
	}
	if len(result.Results) != len(suite.Samples) {
		t.Fatalf("result count = %d, want %d", len(result.Results), len(suite.Samples))
	}
}

func TestReplayRejectsWrongCallerAndRun(t *testing.T) {
	catalog, _ := locale.LoadCatalog("../../testdata/rules/rules.json")
	suite, _ := LoadSuite("../../testdata/replay/samples.json")
	runner := NewRunner(locale.NewEngine(catalog))

	if _, err := runner.Run(suite, "wrong-caller", "RUN-20261206-001"); err == nil {
		t.Error("expected caller mismatch error")
	}
	if _, err := runner.Run(suite, "billing-ui", "BAD-RUN"); err == nil {
		t.Error("expected run number mismatch error")
	}
}

func TestReplayDetectsBrokenExpectation(t *testing.T) {
	catalog, _ := locale.LoadCatalog("../../testdata/rules/rules.json")
	suite := Suite{
		CallerID:  "c",
		RunNumber: "r",
		Samples: []Sample{{
			Name: "bad", Locale: "en-US", Kind: locale.KindCurrency,
			Raw: "1", ExpectLocalized: "WRONG", ExpectCurrency: "USD",
		}},
	}
	result, err := NewRunner(locale.NewEngine(catalog)).Run(suite, "c", "r")
	if err != nil {
		t.Fatal(err)
	}
	if result.Pass || result.Results[0].Pass {
		t.Fatalf("expected failing result, got %+v", result)
	}
}
