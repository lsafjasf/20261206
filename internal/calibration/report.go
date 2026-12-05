package calibration

import (
	"sort"
	"time"
)

const (
	// BucketCount splits [0,1] into equal-width buckets.
	BucketCount = 10
	// MinSampleSize is the minimum total samples before a threshold may change.
	MinSampleSize = 30
	// MinBucketSamples is the minimum per-bucket samples for the bucket to
	// count toward the applicable range.
	MinBucketSamples = 3
	// DriftEpsilon flags a bucket as drifted when |meanNew-meanOld| exceeds it.
	DriftEpsilon = 0.15
)

// Bucket aggregates old/new scores inside one score interval.
type Bucket struct {
	Index    int     `json:"index"`
	Lo       float64 `json:"lo"`
	Hi       float64 `json:"hi"`
	Count    int     `json:"count"`
	MeanOld  float64 `json:"mean_old"`
	MeanNew  float64 `json:"mean_new"`
	Drift    float64 `json:"drift"`
	Drifted  bool    `json:"drifted"`
	Disputed int     `json:"disputed"`
}

// DisputedSample is a sample where old and new reviews disagree, with the
// origin of the sample attached.
type DisputedSample struct {
	SampleID   string  `json:"sample_id"`
	Source     string  `json:"source"`
	Confidence string  `json:"confidence"`
	OldScore   float64 `json:"old_score"`
	NewScore   float64 `json:"new_score"`
	Reason     string  `json:"reason"`
}

// Report is the calibration report for an old->new model comparison.
type Report struct {
	OldVersion      string           `json:"old_version"`
	NewVersion      string           `json:"new_version"`
	OldThreshold    float64          `json:"old_threshold"`
	NewThreshold    float64          `json:"new_threshold"`
	SampleSize      int              `json:"sample_size"`
	MinSampleSize   int              `json:"min_sample_size"`
	ObserveOnly     bool             `json:"observe_only"`
	ApplicableLo    float64          `json:"applicable_lo"`
	ApplicableHi    float64          `json:"applicable_hi"`
	Applicable      bool             `json:"applicable"`
	Buckets         []Bucket         `json:"buckets"`
	DisputedSamples []DisputedSample `json:"disputed_samples"`
	GeneratedAt     time.Time        `json:"generated_at"`
}

func bucketIndex(score float64) int {
	if score < 0 {
		return 0
	}
	i := int(score * BucketCount)
	if i >= BucketCount {
		return BucketCount - 1
	}
	return i
}

func decision(score, threshold float64) string {
	if score >= threshold {
		return "approve"
	}
	return "reject"
}

// BuildReport buckets paired old/new scores, flags drifted buckets and
// disputed samples, and states sample size plus applicable range.
func BuildReport(samples []ReviewSample, oldVersion, newVersion string, oldThreshold, newThreshold float64) Report {
	r := Report{
		OldVersion:   oldVersion,
		NewVersion:   newVersion,
		OldThreshold: oldThreshold,
		NewThreshold: newThreshold,
		GeneratedAt:  time.Now().UTC(),
	}
	buckets := make([]Bucket, BucketCount)
	var sumOld, sumNew [BucketCount]float64
	for i := range buckets {
		buckets[i].Index = i
		buckets[i].Lo = float64(i) / BucketCount
		buckets[i].Hi = float64(i+1) / BucketCount
	}
	for _, s := range samples {
		if s.OldVersion != oldVersion || s.NewVersion != newVersion {
			continue
		}
		r.SampleSize++
		bi := bucketIndex(s.NewScore)
		sumOld[bi] += s.OldScore
		sumNew[bi] += s.NewScore
		buckets[bi].Count++
		if d := disputeReason(s, oldThreshold, newThreshold); d != "" {
			buckets[bi].Disputed++
			r.DisputedSamples = append(r.DisputedSamples, DisputedSample{
				SampleID:   s.ID,
				Source:     s.Source,
				Confidence: s.Confidence,
				OldScore:   s.OldScore,
				NewScore:   s.NewScore,
				Reason:     d,
			})
		}
	}
	for i := range buckets {
		if buckets[i].Count > 0 {
			buckets[i].MeanOld = sumOld[i] / float64(buckets[i].Count)
			buckets[i].MeanNew = sumNew[i] / float64(buckets[i].Count)
			buckets[i].Drift = buckets[i].MeanNew - buckets[i].MeanOld
			if d := buckets[i].Drift; d > DriftEpsilon || d < -DriftEpsilon {
				buckets[i].Drifted = true
			}
		}
	}
	r.Buckets = buckets
	r.MinSampleSize = MinSampleSize
	r.ObserveOnly = r.SampleSize < MinSampleSize
	lo, hi, ok := applicableRange(buckets)
	r.ApplicableLo, r.ApplicableHi, r.Applicable = lo, hi, ok
	sort.Slice(r.DisputedSamples, func(i, j int) bool {
		return r.DisputedSamples[i].SampleID < r.DisputedSamples[j].SampleID
	})
	return r
}

// disputeReason reports why a paired sample is disputed, or "".
func disputeReason(s ReviewSample, oldThreshold, newThreshold float64) string {
	if decision(s.OldScore, oldThreshold) != decision(s.NewScore, newThreshold) {
		return "decision-flip"
	}
	if s.Confidence == "low" {
		return "low-confidence"
	}
	return ""
}

// applicableRange returns the widest contiguous bucket span (by new score)
// where every bucket holds at least MinBucketSamples samples.
func applicableRange(buckets []Bucket) (lo, hi float64, ok bool) {
	bestLen := 0
	for i := 0; i < len(buckets); {
		if buckets[i].Count < MinBucketSamples {
			i++
			continue
		}
		j := i
		for j < len(buckets) && buckets[j].Count >= MinBucketSamples {
			j++
		}
		if j-i > bestLen {
			bestLen = j - i
			lo, hi, ok = buckets[i].Lo, buckets[j-1].Hi, true
		}
		i = j
	}
	return lo, hi, ok
}
