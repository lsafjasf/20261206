package main

import (
	"math"
	"sort"
)

const (
	binCount = 10
	wilsonZ  = 1.96
	// minDriftSamples is the minimum bin size before a single observation
	// can be flagged as calibration drift.
	minDriftSamples = 5
)

// wilsonInterval returns the Wilson score interval for k successes in n
// trials at the configured confidence level.
func wilsonInterval(k, n int) (float64, float64) {
	if n == 0 {
		return 0, 1
	}
	p := float64(k) / float64(n)
	z2 := wilsonZ * wilsonZ
	denom := 1 + z2/float64(n)
	center := (p + z2/(2*float64(n))) / denom
	half := wilsonZ * math.Sqrt(p*(1-p)/float64(n)+z2/(4*float64(n)*float64(n))) / denom
	lo := center - half
	hi := center + half
	if lo < 0 {
		lo = 0
	}
	if hi > 1 {
		hi = 1
	}
	return lo, hi
}

// buildCalibration buckets samples into fixed-width confidence bins and
// computes an empirical accuracy interval per bin.
func buildCalibration(task, version string, samples []Sample) Calibration {
	bins := make([]Bin, binCount)
	for i := range bins {
		bins[i] = Bin{
			Lower:         float64(i) / binCount,
			Upper:         float64(i+1) / binCount,
			IntervalLower: 0,
			IntervalUpper: 1,
		}
	}
	total := 0
	for _, s := range samples {
		if s.Task != task || s.Version != version {
			continue
		}
		total++
		idx := binIndex(s.Confidence)
		bins[idx].Count++
		if s.Correct {
			bins[idx].Correct++
		}
	}
	for i := range bins {
		if bins[i].Count == 0 {
			continue
		}
		bins[i].Accuracy = float64(bins[i].Correct) / float64(bins[i].Count)
		bins[i].IntervalLower, bins[i].IntervalUpper = wilsonInterval(bins[i].Correct, bins[i].Count)
	}
	return Calibration{Task: task, Version: version, Bins: bins, Total: total}
}

func binIndex(confidence float64) int {
	if confidence < 0 {
		confidence = 0
	}
	if confidence > 1 {
		confidence = 1
	}
	idx := int(confidence * binCount)
	if idx >= binCount {
		idx = binCount - 1
	}
	return idx
}

// intervalFor returns the calibrated accuracy interval for a confidence
// value, and whether the covering bin has any samples.
func (c Calibration) intervalFor(confidence float64) (float64, float64, int, bool) {
	b := c.Bins[binIndex(confidence)]
	if b.Count == 0 {
		return 0, 1, 0, false
	}
	return b.IntervalLower, b.IntervalUpper, b.Count, true
}

// anomalyKinds inspects a feedback sample against the calibration and
// reports confidence/accuracy mismatches that need human review.
func anomalyKinds(c Calibration, s Sample, highCut, lowCut float64) []string {
	var kinds []string
	if s.Confidence >= highCut && !s.Correct {
		kinds = append(kinds, AnomalyHighScoreError)
	}
	if s.Confidence <= lowCut && s.Correct {
		kinds = append(kinds, AnomalyLowScoreCorrect)
	}
	if lo, hi, n, ok := c.intervalFor(s.Confidence); ok && n >= minDriftSamples {
		observed := 0.0
		if s.Correct {
			observed = 1.0
		}
		const eps = 1e-9
		if observed < lo-eps || observed > hi+eps {
			kinds = append(kinds, AnomalyCalibrationDrift)
		}
	}
	return kinds
}

// sortedKeys returns deterministic ordering for map keys.
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
