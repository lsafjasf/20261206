package extract

import (
	"testing"

	"contractobligations/internal/domain"
)

func TestFindVagueTermsEnglishAndChinese(t *testing.T) {
	terms := FindVagueTerms("Party A shall make reasonable and 及时 efforts")
	want := map[string]bool{"reasonable": true, "及时": true}
	if len(terms) != 2 {
		t.Fatalf("expected two vague terms, got %v", terms)
	}
	for _, term := range terms {
		if !want[term] {
			t.Fatalf("unexpected term %q", term)
		}
	}
}

func TestExtractAmbiguousAndMultipleExceptions(t *testing.T) {
	c := domain.Clause{
		ID:         "c1",
		ContractID: "k1",
		Kind:       domain.KindObligation,
		Text:       "deliver in a timely manner",
		ExceptIDs:  []string{"e1", "e2"},
		Source:     domain.Provenance{Document: "contract.pdf", Locator: "§3.1"},
	}
	report := Extract(c)
	if !report.Ambiguous {
		t.Fatal("expected ambiguous clause")
	}
	if !report.MultipleExceptions || report.ExceptionCount != 2 {
		t.Fatalf("expected multiple exceptions, got %+v", report)
	}
	if report.Source.ExtractorVersion != MockExtractorVersion {
		t.Fatalf("missing extractor provenance: %+v", report.Source)
	}
	if report.Source.Origin != "local-mock" {
		t.Fatalf("mock extractor must be local, got %q", report.Source.Origin)
	}
}

func TestExtractClearClause(t *testing.T) {
	c := domain.Clause{ID: "c2", Text: "pay 1000 USD within 10 days", ExceptIDs: []string{"e1"}}
	report := Extract(c)
	if report.Ambiguous || report.MultipleExceptions {
		t.Fatalf("clear clause misclassified: %+v", report)
	}
}
