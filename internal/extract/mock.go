// Package extract provides a local, deterministic mock clause extractor.
//
// It never performs network calls: ambiguous wording and multiple exceptions
// are recognized from fixed vocabularies so tests and demos are reproducible.
package extract

import (
	"sort"
	"strings"

	"contractobligations/internal/domain"
)

const MockExtractorVersion = "mock-extractor-1.0"

// vagueTerms lists expressions that make an obligation ambiguous. Both English
// and Chinese contract wording are covered.
var vagueTerms = []string{
	"reasonable", "appropriate", "timely", "as soon as possible", "asap",
	"material", "sufficient", "necessary", "best effort", "promptly",
	"适当", "合理", "及时", "尽快", "必要时", "酌情", "重大", "充分", "尽可能",
}

type ExtractionReport struct {
	ClauseID           string            `json:"clauseId"`
	ContractID         string            `json:"contractId"`
	Ambiguous          bool              `json:"ambiguous"`
	AmbiguityReasons   []string          `json:"ambiguityReasons,omitempty"`
	MatchedVagueTerms  []string          `json:"matchedVagueTerms,omitempty"`
	ReferenceCount     int               `json:"referenceCount"`
	ExceptionCount     int               `json:"exceptionCount"`
	MultipleExceptions bool              `json:"multipleExceptions"`
	ExceptIDs          []string          `json:"exceptIds"`
	Source             domain.Provenance `json:"source"`
}

// FindVagueTerms reports which vague expressions occur in text (lowercase,
// deterministic order).
func FindVagueTerms(text string) []string {
	lower := strings.ToLower(text)
	matched := []string{}
	for _, term := range vagueTerms {
		if strings.Contains(lower, strings.ToLower(term)) {
			matched = append(matched, term)
		}
	}
	sort.Strings(matched)
	return matched
}

// Extract analyzes one clause locally and returns a structured report.
func Extract(c domain.Clause) ExtractionReport {
	terms := FindVagueTerms(c.Text)
	except := append([]string(nil), c.ExceptIDs...)
	sort.Strings(except)

	reasons := make([]string, 0, len(terms))
	for _, term := range terms {
		reasons = append(reasons, "vague term \""+term+"\" needs human interpretation")
	}

	return ExtractionReport{
		ClauseID:           c.ID,
		ContractID:         c.ContractID,
		Ambiguous:          len(terms) > 0,
		AmbiguityReasons:   reasons,
		MatchedVagueTerms:  terms,
		ReferenceCount:     len(c.RefIDs),
		ExceptionCount:     len(except),
		MultipleExceptions: len(except) > 1,
		ExceptIDs:          except,
		Source: domain.Provenance{
			Origin:           "local-mock",
			Document:         c.Source.Document,
			Locator:          c.Source.Locator,
			ExtractorVersion: MockExtractorVersion,
		},
	}
}

// ExtractBatch analyzes many clauses and returns reports sorted by clause ID.
func ExtractBatch(clauses []domain.Clause) []ExtractionReport {
	reports := make([]ExtractionReport, 0, len(clauses))
	for _, c := range clauses {
		reports = append(reports, Extract(c))
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].ClauseID < reports[j].ClauseID })
	return reports
}
