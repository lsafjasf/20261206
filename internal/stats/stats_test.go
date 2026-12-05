package stats

import (
	"math"
	"testing"
)

func approx(t *testing.T, got, want, tol float64, label string) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v (tol %v)", label, got, want, tol)
	}
}

func TestZForAlphaKnownValues(t *testing.T) {
	approx(t, ZForAlpha(0.05), 1.959964, 1e-4, "z(0.05)")
	approx(t, ZForAlpha(0.01), 2.575829, 1e-4, "z(0.01)")
	approx(t, ZForAlpha(0.10), 1.644854, 1e-4, "z(0.10)")
}

func TestInvNormalCDFSymmetry(t *testing.T) {
	for _, p := range []float64{0.1, 0.25, 0.49, 0.5, 0.75, 0.9} {
		z := invNormalCDF(p)
		if p < 0.5 {
			approx(t, z, -invNormalCDF(1-p), 1e-9, "symmetry")
		}
	}
	if z := invNormalCDF(0.5); math.Abs(z) > 1e-12 {
		t.Fatalf("invCDF(0.5) = %v, want 0", z)
	}
}

func TestSampleSizeDeterministicAndMonotone(t *testing.T) {
	n1 := SampleSize(0.05, 0.2, 1.0, 2.0)
	n2 := SampleSize(0.05, 0.2, 1.0, 2.0)
	if n1 != n2 || n1 <= 0 {
		t.Fatalf("sample size not stable: %d vs %d", n1, n2)
	}
	// Smaller detectable effect requires a larger sample.
	nSmallEffect := SampleSize(0.05, 0.2, 0.5, 2.0)
	if nSmallEffect <= n1 {
		t.Fatalf("smaller MDE should need more samples: %d <= %d", nSmallEffect, n1)
	}
}

func TestSampleSizeKnownFormula(t *testing.T) {
	// Two groups, unit variance each, MDE=1, alpha=0.05, beta=0.2:
	// n = (1.96+0.8416)^2 * 2 / 1 ~= 15.69 -> 16.
	n := SampleSize(0.05, 0.2, 1.0, 2.0)
	if n != 16 {
		t.Fatalf("SampleSize = %d, want 16", n)
	}
}

func TestDifferenceCISignificance(t *testing.T) {
	control := GroupSummary{N: 400, Mean: 100, StdDev: 10}
	treatment := GroupSummary{N: 400, Mean: 96, StdDev: 10}
	ci := DifferenceCI(control, treatment, 0.05)
	if !(ci.Upper < 0) {
		t.Fatalf("expected CI fully below zero, got [%.3f, %.3f]", ci.Lower, ci.Upper)
	}
	if ci.Point != -4 {
		t.Fatalf("point delta = %v, want -4", ci.Point)
	}
}

func TestAdjustedAlpha(t *testing.T) {
	if got := AdjustedAlpha(0.05, 1); got != 0.05 {
		t.Fatalf("single metric alpha changed: %v", got)
	}
	if got := AdjustedAlpha(0.05, 4); got != 0.0125 {
		t.Fatalf("bonferroni alpha = %v, want 0.0125", got)
	}
}
