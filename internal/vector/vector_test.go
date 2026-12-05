package vector

import (
	"errors"
	"math"
	"testing"
)

func TestCosineSimilarityKnownValues(t *testing.T) {
	same, err := CosineSimilarity(Vector{1, 2, 3}, Vector{1, 2, 3})
	if err != nil || math.Abs(same-1) > 1e-9 {
		t.Fatalf("identical vectors: score=%v err=%v", same, err)
	}
	orth, err := CosineSimilarity(Vector{1, 0}, Vector{0, 1})
	if err != nil || math.Abs(orth) > 1e-9 {
		t.Fatalf("orthogonal vectors: score=%v err=%v", orth, err)
	}
	if _, err := CosineSimilarity(Vector{1, 2}, Vector{1}); !errors.Is(err, ErrDimensionMismatch) {
		t.Fatalf("expected ErrDimensionMismatch, got %v", err)
	}
	zero, err := CosineSimilarity(Vector{0, 0}, Vector{1, 1})
	if err != nil || zero != 0 {
		t.Fatalf("zero norm should yield 0 without error, got %v %v", zero, err)
	}
}

func TestRankOrdersByScore(t *testing.T) {
	query := Vector{1, 0}
	items := []RankItem{
		{ID: "far", Shard: "s0", Values: Vector{0, 1}},
		{ID: "near", Shard: "s0", Values: Vector{0.99, 0.141}},
		{ID: "exact", Shard: "s1", Values: Vector{1, 0}},
	}
	matches, err := Rank(query, items, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].ID != "exact" || matches[0].Rank != 1 || matches[1].ID != "near" {
		t.Fatalf("unexpected ranking: %+v", matches)
	}
	if matches[0].Score < matches[1].Score {
		t.Fatal("scores must be descending")
	}
}

func TestRNGDeterministic(t *testing.T) {
	a := NewRNG(42)
	b := NewRNG(42)
	for i := 0; i < 100; i++ {
		if a.Float64() != b.Float64() {
			t.Fatal("same seed must produce identical sequence")
		}
	}
	r := NewRNG(7)
	for i := 0; i < 1000; i++ {
		f := r.Float64()
		if f < 0 || f >= 1 {
			t.Fatalf("Float64 out of range: %v", f)
		}
		j := r.Jitter(0.12)
		if j < 0.88 || j > 1.12 {
			t.Fatalf("jitter out of bounds: %v", j)
		}
	}
}

func TestPercentile(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if got := Percentile(values, 50); got != 5 {
		t.Fatalf("p50 = %v, want 5", got)
	}
	if got := Percentile(values, 100); got != 10 {
		t.Fatalf("p100 = %v, want 10", got)
	}
	if got := Percentile(nil, 95); got != 0 {
		t.Fatalf("empty percentile = %v, want 0", got)
	}
	if Mean([]float64{2, 4}) != 3 {
		t.Fatalf("mean mismatch")
	}
}
