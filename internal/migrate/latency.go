package migrate

import (
	"math"
	"time"

	"vectormigrate/internal/index"
	"vectormigrate/internal/vector"
)

// roundMS rounds to microsecond-ish precision for reported milliseconds.
func roundMS(v float64, digits int) float64 {
	pow := math.Pow(10, float64(digits))
	return math.Round(v*pow) / pow
}

// simulatedQueryMS is the deterministic query latency model. It combines a
// per-version base cost, scan cost proportional to vectors*dim and shard
// fan-out, with seeded +/-12% jitter.
func simulatedQueryMS(rng *vector.RNG, version index.Version, dim, vectors, shards int) float64 {
	base := 6.0
	if version == index.V2 {
		base = 4.2
	}
	scan := float64(vectors*dim) * 0.000045
	fanout := float64(shards) * 0.55
	return roundMS((base+scan+fanout)*rng.Jitter(0.12), 3)
}

// simulatedTransferMS models shard transfer cost for a migration batch.
func simulatedTransferMS(rng *vector.RNG, vectors, dim int) float64 {
	base := 18.0 + float64(vectors*dim)*0.018
	return roundMS(base*rng.Jitter(0.15), 3)
}

// measureSearch runs fn reps times and returns median wall milliseconds plus
// all samples.
func measureSearch(reps int, fn func() error) (float64, []float64) {
	if reps < 1 {
		reps = 1
	}
	samples := make([]float64, 0, reps)
	for i := 0; i < reps; i++ {
		start := time.Now()
		_ = fn()
		elapsed := time.Since(start).Seconds() * 1000
		samples = append(samples, roundMS(elapsed, 4))
	}
	return vector.Percentile(samples, 50), samples
}

// statsFromSamples builds a LatencyStats summary.
func statsFromSamples(samples []float64) LatencyStats {
	if len(samples) == 0 {
		return LatencyStats{}
	}
	minV, maxV := samples[0], samples[0]
	for _, v := range samples[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return LatencyStats{
		Count: len(samples),
		Mean:  vector.Mean(samples),
		P50:   vector.Percentile(samples, 50),
		P95:   vector.Percentile(samples, 95),
		P99:   vector.Percentile(samples, 99),
		Min:   roundMS(minV, 3),
		Max:   roundMS(maxV, 3),
	}
}

// buildLatencyGroup aggregates query results belonging to one phase/version.
func buildLatencyGroup(phase string, version index.Version, results []QueryResult) LatencyGroup {
	group := LatencyGroup{Phase: phase, ActiveVersion: version, QueryCount: len(results)}
	var sim, meas []float64
	obs := 0
	for _, res := range results {
		sim = append(sim, res.Latency.SimulatedSamplesMS...)
		meas = append(meas, res.Latency.MeasuredSamplesMS...)
		obs += len(res.Latency.SimulatedSamplesMS)
	}
	group.Observations = obs
	group.Simulated = statsFromSamples(sim)
	group.Measured = statsFromSamples(meas)
	return group
}

// seedForQuery derives a stable per-query simulation seed.
func seedForQuery(base int64, req QueryRequest, queryIndex int) int64 {
	if req.Seed != 0 {
		return req.Seed
	}
	h := base + int64(queryIndex)*7919 + int64(req.TopK)*131 + int64(req.Repetitions)*17
	if req.QueryID != "" {
		for i := 0; i < len(req.QueryID); i++ {
			h = h*31 + int64(req.QueryID[i])
		}
	}
	return h
}
