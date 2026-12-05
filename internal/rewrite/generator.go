// Package rewrite generates versioned query rewrites and validates them
// against the original snapshot before any recall is allowed.
package rewrite

import (
	"strings"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/mock"
)

const (
	StrategySynonymExpand = "synonym_expand"
	StrategyScopeWiden    = "scope_widen"
	StrategyNegationRelax = "negation_relax"
)

// Generator builds deterministic variants from an ambiguous mock question.
type Generator struct{}

// NewGenerator returns a stateless deterministic rewrite generator.
func NewGenerator() *Generator { return &Generator{} }

// Generate creates three rewrite versions:
//  1. synonym expansion with every original constraint preserved;
//  2. explicit scope widening that keeps negations and all other filters;
//  3. an aggressive negation-removal candidate (only when a negation exists).
//
// The third candidate is deliberately generated so the guard can invalidate it
// and stop the pipeline before recall.
func (g *Generator) Generate(snapshot domain.QuerySnapshot, q mock.AmbiguousQuery, now time.Time) []domain.RewriteVariant {
	base := domain.CloneConstraints(snapshot.Original.Constraints)
	out := []domain.RewriteVariant{
		{
			ID:                 "rw-01-" + StrategySynonymExpand,
			SnapshotID:         snapshot.ID,
			SnapshotDigest:     snapshot.Digest,
			Version:            1,
			Strategy:           StrategySynonymExpand,
			Label:              "同义扩展（保留全部过滤约束）",
			Text:               synonymText(q),
			ScopeBroadened:     false,
			Constraints:        base,
			PreservedNegations: []string{},
			GeneratedAt:        now,
		},
		{
			ID:                 "rw-02-" + StrategyScopeWiden,
			SnapshotID:         snapshot.ID,
			SnapshotDigest:     snapshot.Digest,
			Version:            2,
			Strategy:           StrategyScopeWiden,
			Label:              "范围放宽（保留否定与预算约束）",
			Text:               scopeText(q),
			ScopeBroadened:     true,
			Constraints:        widenConstraints(snapshot.Original.Constraints, q.ScopeOptions, "rw-02-"+StrategyScopeWiden),
			PreservedNegations: []string{},
			GeneratedAt:        now,
		},
	}
	if len(snapshot.Original.Negations) == 0 {
		return out
	}
	out = append(out, domain.RewriteVariant{
		ID:                 "rw-03-" + StrategyNegationRelax,
		SnapshotID:         snapshot.ID,
		SnapshotDigest:     snapshot.Digest,
		Version:            3,
		Strategy:           StrategyNegationRelax,
		Label:              "激进扩召回（移除否定限制，风险候选）",
		Text:               relaxText(snapshot.Original),
		ScopeBroadened:     true,
		NegationChanged:    true,
		Constraints:        withoutNegation(snapshot.Original.Constraints),
		PreservedNegations: []string{},
		GeneratedAt:        now,
	})
	return out
}

func synonymText(q mock.AmbiguousQuery) string {
	if len(q.Synonyms) == 0 {
		return q.Text
	}
	if q.Language == "en" {
		return q.Text + " Synonyms: " + strings.Join(q.Synonyms, " ")
	}
	return q.Text + " 同义检索词：" + strings.Join(q.Synonyms, " ")
}

func scopeText(q mock.AmbiguousQuery) string {
	scope := ""
	if len(q.ScopeOptions) > 0 {
		scope = q.ScopeOptions[0]
	}
	if q.Language == "en" {
		return q.Text + " (scope broadened to: " + scope + "; negation and other filters unchanged)"
	}
	return q.Text + "（范围放宽至：" + scope + "；否定与预算约束不变）"
}

func widenConstraints(in []domain.Constraint, options []string, variantID string) []domain.Constraint {
	out := domain.CloneConstraints(in)
	if len(options) == 0 {
		return out
	}
	for i := range out {
		if out[i].Field != "category" || out[i].Operator != "in" {
			continue
		}
		out[i].Values = append(out[i].Values, options...)
		out[i].Note = "category scope broadened to include " + strings.Join(options, ",") +
			"; negation and other filters unchanged"
		out[i].Source = variantID
		return out
	}
	// No category filter: add the expansion explicitly rather than hiding it.
	out = append(out, domain.Constraint{
		Field:    "category",
		Operator: "in",
		Values:   append([]string(nil), options...),
		Source:   variantID,
		Note:     "explicit scope expansion added by the rewrite",
	})
	return out
}

func withoutNegation(in []domain.Constraint) []domain.Constraint {
	out := make([]domain.Constraint, 0, len(in))
	for _, c := range in {
		if c.Negation || c.Operator == "not_contains" {
			continue
		}
		clone := c
		clone.Values = append([]string(nil), c.Values...)
		out = append(out, clone)
	}
	return out
}

func relaxText(original domain.OriginalQuery) string {
	text := original.Text
	for _, neg := range original.Negations {
		if neg.Phrase == "" {
			continue
		}
		text = strings.Replace(text, neg.Phrase, "", 1)
	}
	text = strings.Join(strings.Fields(text), " ")
	text = strings.ReplaceAll(text, "，，", "，")
	text = strings.ReplaceAll(text, " ,", ",")
	return text
}
