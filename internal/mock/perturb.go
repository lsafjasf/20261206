// Package mock is the local perturbation generator. It produces variant
// inputs from real evidence, but it never judges ground truth: every
// output is explicitly marked unvalidated, and the mock verifies the
// current store state before generating anything.
package mock

import (
	"errors"
	"fmt"
	"strings"

	"boundarysvc/internal/model"
	"boundarysvc/internal/store"
)

// ErrRetiredEvidence is returned when the mock is asked to perturb an
// evidence item that is no longer active.
var ErrRetiredEvidence = errors.New("evidence is retired; state check failed")

// Generator is the local mock. It depends on the store only to verify
// current state, never to decide whether a sample is correct.
type Generator struct {
	st *store.Store
}

func New(st *store.Store) *Generator { return &Generator{st: st} }

// strategies are deterministic boundary perturbations.
var strategies = []struct {
	name string
	fn   func(string) string
}{
	{"trim-edge", func(s string) string { return strings.TrimSpace(s) }},
	{"pad-edge", func(s string) string { return " " + s + " " }},
	{"empty", func(string) string { return "" }},
	{"repeat-tail", func(s string) string {
		if s == "" {
			return s
		}
		return s + s[len(s)-1:]
	}},
	{"case-flip", func(s string) string {
		r := []rune(s)
		for i, c := range r {
			if 'a' <= c && c <= 'z' {
				r[i] = c - 'a' + 'A'
			} else if 'A' <= c && c <= 'Z' {
				r[i] = c - 'A' + 'a'
			}
		}
		return string(r)
	}},
}

// Perturb verifies the evidence's current state, then generates one
// variant per strategy. It does not judge truth: each variant's
// rationale states the output is unvalidated mock output.
func (g *Generator) Perturb(evidenceID string) ([]model.Variant, error) {
	// State check: the mock must confirm the evidence still exists and
	// is active before generating anything.
	e, err := g.st.GetEvidence(evidenceID)
	if err != nil {
		return nil, fmt.Errorf("state check: %w", err)
	}
	if e.Retired {
		return nil, ErrRetiredEvidence
	}
	vars := make([]model.Variant, 0, len(strategies))
	for _, st := range strategies {
		content := st.fn(e.Input)
		rationale := fmt.Sprintf(
			"local-mock perturbation %q of evidence %s (source %q); unvalidated, truth not judged by mock",
			st.name, e.ID, e.Source)
		v, err := g.st.AddVariant(e.ID, content, "local-mock", rationale)
		if err != nil {
			return nil, err
		}
		vars = append(vars, v)
	}
	return vars, nil
}
