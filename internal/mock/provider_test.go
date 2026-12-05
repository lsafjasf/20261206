package mock_test

import (
	"testing"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/mock"
)

func TestProviderIsDeterministicAndDeepCopies(t *testing.T) {
	p := mock.NewProvider()
	ids := p.IDs()
	if len(ids) < 4 {
		t.Fatalf("expected at least 4 ambiguous mock questions, got %d", len(ids))
	}
	q, err := p.Query("amb-neg-nuts")
	if err != nil {
		t.Fatalf("query mock: %v", err)
	}
	if q.Text != "找不含坚果的零食，适合办公室分享的" {
		t.Fatalf("original text changed: %q", q.Text)
	}
	if len(q.Negations) != 1 || q.Negations[0].Token != "不含" || q.Negations[0].Target != "坚果" {
		t.Fatalf("negation not exposed by mock: %+v", q.Negations)
	}
	if len(q.Constraints) < 2 {
		t.Fatalf("mock constraints missing: %+v", q.Constraints)
	}
	// Mutating a returned record must not mutate the provider.
	q.Constraints[0].Values[0] = "mutated"
	again, _ := p.Query("amb-neg-nuts")
	if again.Constraints[0].Values[0] != "坚果" {
		t.Fatalf("provider leaked mutable constraint values: %+v", again.Constraints[0])
	}
	if _, err := p.Query("missing"); err != nil && err != mock.ErrNotFound {
		t.Fatalf("unexpected missing error: %v", err)
	}
}

func TestOriginalSharesNormalizationAndSource(t *testing.T) {
	p := mock.NewProvider()
	q, err := p.Query("amb-neg-laptop")
	if err != nil {
		t.Fatal(err)
	}
	original := q.Original()
	if original.Source != "mock" || original.MockID != "amb-neg-laptop" {
		t.Fatalf("unexpected provenance: %+v", original)
	}
	if original.Normalized != domain.Normalize(original.Text) {
		t.Fatalf("normalized text mismatch: %q", original.Normalized)
	}
}
