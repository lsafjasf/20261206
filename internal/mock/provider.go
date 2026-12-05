// Package mock supplies deterministic ambiguous questions to the rewrite
// service. No network or third-party model is involved.
package mock

import (
	"errors"
	"sort"
	"strings"

	"rewriteguard/internal/domain"
)

// ErrNotFound is returned when a mock question id does not exist.
var ErrNotFound = errors.New("mock question not found")

// AmbiguousQuery is a local mock record. Negations and Constraints are
// explicit so the service never has to infer them from a rewrite.
type AmbiguousQuery struct {
	ID           string              `json:"id"`
	Text         string              `json:"text"`
	Language     string              `json:"language"`
	Ambiguity    string              `json:"ambiguity"`
	Negations    []domain.Negation   `json:"negations"`
	Constraints  []domain.Constraint `json:"constraints"`
	Synonyms     []string            `json:"synonyms"`
	ScopeOptions []string            `json:"scope_options"`
	Category     string              `json:"category"`
}

// Provider is an in-memory local mock with immutable seed data.
type Provider struct {
	queries map[string]AmbiguousQuery
	order   []string
}

// NewProvider returns the built-in ambiguous question set.
func NewProvider() *Provider {
	seeds := builtinQueries()
	p := &Provider{queries: make(map[string]AmbiguousQuery, len(seeds))}
	for _, q := range seeds {
		p.queries[q.ID] = q
		p.order = append(p.order, q.ID)
	}
	// The seed order is stable but sort ids as well so API listings are
	// reproducible regardless of map iteration.
	sort.Strings(p.order)
	return p
}

// Queries returns deep copies of all mock questions.
func (p *Provider) Queries() []AmbiguousQuery {
	out := make([]AmbiguousQuery, 0, len(p.order))
	for _, id := range p.order {
		out = append(out, cloneQuery(p.queries[id]))
	}
	return out
}

// Query returns one deep copy of a mock question.
func (p *Provider) Query(id string) (AmbiguousQuery, error) {
	q, ok := p.queries[strings.TrimSpace(id)]
	if !ok {
		return AmbiguousQuery{}, ErrNotFound
	}
	return cloneQuery(q), nil
}

// IDs returns the available mock question ids.
func (p *Provider) IDs() []string {
	return append([]string(nil), p.order...)
}

// Original returns the immutable original question representation used by a
// query snapshot.
func (q AmbiguousQuery) Original() domain.OriginalQuery {
	return domain.OriginalQuery{
		Text:        q.Text,
		Normalized:  domain.Normalize(q.Text),
		Language:    q.Language,
		Source:      "mock",
		MockID:      q.ID,
		Ambiguity:   q.Ambiguity,
		Negations:   cloneNegations(q.Negations),
		Constraints: domain.CloneConstraints(q.Constraints),
	}
}

func cloneQuery(q AmbiguousQuery) AmbiguousQuery {
	q.Negations = append([]domain.Negation(nil), q.Negations...)
	q.Constraints = domain.CloneConstraints(q.Constraints)
	q.Synonyms = append([]string(nil), q.Synonyms...)
	q.ScopeOptions = append([]string(nil), q.ScopeOptions...)
	return q
}

func cloneNegations(in []domain.Negation) []domain.Negation {
	out := make([]domain.Negation, len(in))
	copy(out, in)
	return out
}

func builtinQueries() []AmbiguousQuery {
	return []AmbiguousQuery{
		{
			ID:        "amb-scope-phone",
			Text:      "推荐几款学生党用的手机，预算两千以内",
			Language:  "zh",
			Ambiguity: "scope: phone only vs. digital products",
			Constraints: []domain.Constraint{
				{Field: "price_max", Operator: "lte", Values: []string{"2000"}, Source: domain.SourceOriginal, Note: "budget cap from the original question"},
				{Field: "category", Operator: "in", Values: []string{"phone"}, Source: domain.SourceOriginal, Note: "detected product category"},
			},
			Synonyms:     []string{"智能手机", "smartphone"},
			ScopeOptions: []string{"digital"},
			Category:     "phone",
		},
		{
			ID:        "amb-neg-nuts",
			Text:      "找不含坚果的零食，适合办公室分享的",
			Language:  "zh",
			Ambiguity: "negation: nut-free snacks vs. all snacks",
			Negations: []domain.Negation{
				{Token: "不含", Phrase: "不含坚果", Target: "坚果", Language: "zh", Start: 1, End: 3},
			},
			Constraints: []domain.Constraint{
				{Field: "negation", Operator: "not_contains", Values: []string{"坚果"}, Negation: true, Token: "不含", Source: domain.SourceOriginal, Note: "original negation condition"},
				{Field: "category", Operator: "in", Values: []string{"snack"}, Source: domain.SourceOriginal, Note: "detected product category"},
			},
			Synonyms:     []string{"休闲零食", "snacks"},
			ScopeOptions: []string{"food"},
			Category:     "snack",
		},
		{
			ID:        "amb-neg-laptop",
			Text:      "I need a lightweight laptop without a numeric keypad, budget under 6000 yuan",
			Language:  "en",
			Ambiguity: "negation: no numeric keypad vs. any laptop",
			Negations: []domain.Negation{
				{Token: "without", Phrase: "without a numeric keypad", Target: "numeric keypad", Language: "en", Start: 28, End: 35},
			},
			Constraints: []domain.Constraint{
				{Field: "negation", Operator: "not_contains", Values: []string{"numeric keypad"}, Negation: true, Token: "without", Source: domain.SourceOriginal, Note: "original negation condition"},
				{Field: "price_max", Operator: "lte", Values: []string{"6000"}, Source: domain.SourceOriginal, Note: "budget cap from the original question"},
				{Field: "category", Operator: "in", Values: []string{"laptop"}, Source: domain.SourceOriginal, Note: "detected product category"},
			},
			Synonyms:     []string{"notebook computer", "portable computer"},
			ScopeOptions: []string{"digital"},
			Category:     "laptop",
		},
		{
			ID:        "amb-neg-headphone",
			Text:      "想买一款降噪耳机，不要入耳式的，预算一千五以内",
			Language:  "zh",
			Ambiguity: "negation: not in-ear vs. any noise-cancelling headphones",
			Negations: []domain.Negation{
				{Token: "不要", Phrase: "不要入耳式的", Target: "入耳式", Language: "zh", Start: 9, End: 11},
			},
			Constraints: []domain.Constraint{
				{Field: "negation", Operator: "not_contains", Values: []string{"入耳式"}, Negation: true, Token: "不要", Source: domain.SourceOriginal, Note: "original negation condition"},
				{Field: "price_max", Operator: "lte", Values: []string{"1500"}, Source: domain.SourceOriginal, Note: "budget cap from the original question"},
				{Field: "category", Operator: "in", Values: []string{"headphone"}, Source: domain.SourceOriginal, Note: "detected product category"},
			},
			Synonyms:     []string{"主动降噪耳机", "ANC headphones"},
			ScopeOptions: []string{"audio"},
			Category:     "headphone",
		},
	}
}
