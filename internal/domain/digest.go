package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

type digestPayload struct {
	Schema      string       `json:"schema"`
	Text        string       `json:"text"`
	Normalized  string       `json:"normalized"`
	Language    string       `json:"language"`
	MockID      string       `json:"mock_id,omitempty"`
	Negations   []Negation   `json:"negations"`
	Constraints []Constraint `json:"constraints"`
}

// Normalize keeps the original text untouched but provides a stable comparison
// form: trim, collapse whitespace and lower-case ASCII letters.
func Normalize(text string) string {
	text = strings.TrimSpace(text)
	var b strings.Builder
	space := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ComputeSnapshotDigest binds the original question, negations and filter
// constraints. Rewrites store this digest and validation rejects any rewrite
// that references a different snapshot.
func ComputeSnapshotDigest(original OriginalQuery) string {
	payload := digestPayload{
		Schema:      "rewriteguard.snapshot.v1",
		Text:        original.Text,
		Normalized:  Normalize(original.Text),
		Language:    original.Language,
		MockID:      original.MockID,
		Negations:   append([]Negation(nil), original.Negations...),
		Constraints: CloneConstraints(original.Constraints),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(fmt.Sprintf("marshal snapshot digest: %v", err))
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// CloneConstraints makes a deep copy so a rewrite can never mutate the
// original snapshot's filter constraints by sharing slices.
func CloneConstraints(in []Constraint) []Constraint {
	if in == nil {
		return []Constraint{}
	}
	out := make([]Constraint, len(in))
	for i, c := range in {
		out[i] = c
		out[i].Values = append([]string(nil), c.Values...)
	}
	return out
}

// HasNegationConstraint reports whether a rewrite still carries the explicit
// negative filter for target.
func HasNegationConstraint(constraints []Constraint, target, token string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	token = strings.ToLower(strings.TrimSpace(token))
	for _, c := range constraints {
		if !c.Negation || c.Operator != "not_contains" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(c.Token), token) &&
			containsFold(c.Values, target) {
			return true
		}
	}
	return false
}

// ContainsFold performs the negation-word check used before recall.
func ContainsFold(text, needle string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(needle)))
}

func containsFold(values []string, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	for _, v := range values {
		if strings.ToLower(strings.TrimSpace(v)) == want {
			return true
		}
	}
	return false
}

// ConstraintSignature is used to prove that a valid rewrite still carries the
// original non-negation filters. Extra values are allowed only when scope is
// explicitly marked as broadened.
func ConstraintSignature(c Constraint) string {
	values := append([]string(nil), c.Values...)
	for i := range values {
		values[i] = strings.ToLower(strings.TrimSpace(values[i]))
	}
	return strings.ToLower(strings.TrimSpace(c.Field)) + "|" +
		strings.ToLower(strings.TrimSpace(c.Operator)) + "|" +
		strings.Join(values, ",")
}

// Invalidations collects the invalidation reasons from every writable
// rewrite, preserving rewrite order.
func Invalidations(rewrites []RewriteVariant) []Invalidation {
	out := make([]Invalidation, 0)
	for _, rw := range rewrites {
		if rw.Invalidation != nil {
			out = append(out, *rw.Invalidation)
		}
	}
	return out
}
