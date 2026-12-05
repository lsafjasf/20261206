// Package stats provides the deterministic statistical routines used by the
// quality experiment service. It depends only on the Go standard library so
// results are reproducible across machines for fixed inputs.
package stats

import "math"

var (
	sqrt = math.Sqrt
	ln   = math.Log
)

// SampleSize is the fixed-sample size per group required before a metric may
// be judged. n = (z_(1-alpha/2)+z_(1-beta))^2 * (sigma1^2+sigma2^2) / mde^2.
// For binary metrics sigma^2 is the worst-case p(1-p) bound (0.25).
func SampleSize(alpha, beta, mde, varianceSum float64) int {
	if mde <= 0 || varianceSum <= 0 {
		return 0
	}
	za := ZForAlpha(alpha)
	zb := invNormalCDF(1 - beta)
	n := ((za + zb) * (za + zb) * varianceSum) / (mde * mde)
	return int(math.Ceil(n))
}

// GroupSummary holds first- and second-order moments for one experiment group.
type GroupSummary struct {
	N      int     `json:"n"`
	Mean   float64 `json:"mean"`
	StdDev float64 `json:"stdDev"`
}

func Summarize(values []float64) GroupSummary {
	n := len(values)
	if n == 0 {
		return GroupSummary{}
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)
	if n == 1 {
		return GroupSummary{N: 1, Mean: mean}
	}
	var sq float64
	for _, v := range values {
		d := v - mean
		sq += d * d
	}
	return GroupSummary{N: n, Mean: mean, StdDev: math.Sqrt(sq / float64(n-1))}
}

// CI is a difference-of-means confidence interval (Welch, normal critical
// value; exact for large fixed samples used by this service).
type CI struct {
	Point     float64 `json:"point"`
	Lower     float64 `json:"lower"`
	Upper     float64 `json:"upper"`
	Z         float64 `json:"z"`
	HalfWidth float64 `json:"halfWidth"`
}

// DifferenceCI computes CI for mean(treatment)-mean(control) using Welch's
// standard error and the z critical value for alpha.
func DifferenceCI(control, treatment GroupSummary, alpha float64) CI {
	z := ZForAlpha(alpha)
	point := treatment.Mean - control.Mean
	se := math.Sqrt(safeVar(control) + safeVar(treatment))
	hw := z * se
	return CI{Point: point, Lower: point - hw, Upper: point + hw, Z: z, HalfWidth: hw}
}

func safeVar(g GroupSummary) float64 {
	if g.N == 0 {
		return 0
	}
	return g.StdDev * g.StdDev / float64(g.N)
}

// AdjustedAlpha applies Bonferroni correction when comparing several metrics
// simultaneously, guarding against short-term fluctuations looking significant.
func AdjustedAlpha(alpha float64, metricCount int) float64 {
	if metricCount <= 1 {
		return alpha
	}
	return alpha / float64(metricCount)
}
