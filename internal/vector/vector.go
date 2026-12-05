// Package vector provides dimension-aware vector math, deterministic random
// generation and latency statistics. It uses only the Go standard library.
package vector

import (
	"errors"
	"math"
	"sort"
)

// Vector is a dense floating-point embedding.
type Vector []float64

// Dim returns the vector dimension.
func (v Vector) Dim() int { return len(v) }

// DimMismatchError is returned when two vectors of different dimensions are
// compared. Vector indexes are single-dimension, so callers must surface this
// as a routing/dimension error instead of silently truncating.
type DimMismatchError struct {
	Got  int
	Want int
}

func (e *DimMismatchError) Error() string {
	return "vector dimension mismatch: got " + itoa(e.Got) + ", want " + itoa(e.Want)
}

// ErrDimensionMismatch is the sentinel wrapped by DimMismatchError values.
var ErrDimensionMismatch = errors.New("vector dimension mismatch")

func (e *DimMismatchError) Unwrap() error { return ErrDimensionMismatch }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// CosineSimilarity returns cosine similarity in [-1, 1]. A zero norm on either
// side yields 0 without panicking.
func CosineSimilarity(a, b Vector) (float64, error) {
	if len(a) != len(b) {
		return 0, &DimMismatchError{Got: len(a), Want: len(b)}
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0, nil
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB)), nil
}

// Match is one ranked nearest-neighbour hit.
type Match struct {
	Rank  int     `json:"rank"`
	ID    string  `json:"id"`
	Shard string  `json:"shard"`
	Dim   int     `json:"dim"`
	Score float64 `json:"score"`
	Dist  float64 `json:"distance"`
}

// RankItem is a searchable document stored by an index shard.
type RankItem struct {
	ID     string
	Shard  string
	Values Vector
}

// Rank searches all items and returns up to k matches sorted by descending
// cosine score. Dimension mismatch against the query is an error.
func Rank(query Vector, items []RankItem, k int) ([]Match, error) {
	if k <= 0 {
		k = 10
	}
	scored := make([]Match, 0, len(items))
	for _, item := range items {
		score, err := CosineSimilarity(query, item.Values)
		if err != nil {
			return nil, err
		}
		scored = append(scored, Match{
			ID:    item.ID,
			Shard: item.Shard,
			Dim:   len(item.Values),
			Score: round6(score),
			Dist:  round6(1 - score),
		})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].ID < scored[j].ID
	})
	if len(scored) > k {
		scored = scored[:k]
	}
	for i := range scored {
		scored[i].Rank = i + 1
	}
	return scored, nil
}

// Percentile returns the p-th percentile (p in [0,100]) of values using
// the nearest-rank method on a copy of the input.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return round3(sorted[idx])
}

// Mean returns the arithmetic mean.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return round3(sum / float64(len(values)))
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func round6(v float64) float64 { return math.Round(v*1_000_000) / 1_000_000 }
