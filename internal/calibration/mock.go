package calibration

import (
	"fmt"
	"math/rand"
	"time"
)

// MockConfig controls the local mock review generator.
type MockConfig struct {
	Seed       int64
	Count      int
	OldVersion string
	NewVersion string
	// LowConfidenceRate is the share of low-confidence reviews.
	LowConfidenceRate float64
	// OrderSwapRate is the share of samples where the new model reverses the
	// old model's ordering relative to the midpoint (new/old order differs).
	OrderSwapRate float64
}

// DefaultMockConfig yields a deterministic, report-ready dataset.
func DefaultMockConfig() MockConfig {
	return MockConfig{
		Seed:              20261206,
		Count:             120,
		OldVersion:        "review-v1",
		NewVersion:        "review-v2",
		LowConfidenceRate: 0.15,
		OrderSwapRate:     0.20,
	}
}

// GenerateMockSamples builds deterministic paired old/new review scores.
// High-confidence samples track the old score closely; low-confidence samples
// scatter. A configurable share flips side of the 0.5 midpoint so new/old
// ordering differs.
func GenerateMockSamples(cfg MockConfig) []ReviewSample {
	rng := rand.New(rand.NewSource(cfg.Seed))
	samples := make([]ReviewSample, 0, cfg.Count)
	for i := 0; i < cfg.Count; i++ {
		old := clamp01(rng.NormFloat64()*0.22 + 0.55)
		confidence := "high"
		if rng.Float64() < cfg.LowConfidenceRate {
			confidence = "low"
		}
		var newScore float64
		switch {
		case rng.Float64() < cfg.OrderSwapRate:
			// Order swap: mirror the old score across the midpoint so the
			// new model ranks the sample on the opposite side.
			newScore = clamp01(1 - old + rng.NormFloat64()*0.03)
		case confidence == "low":
			newScore = clamp01(old + rng.NormFloat64()*0.18)
		default:
			newScore = clamp01(old + rng.NormFloat64()*0.05)
		}
		samples = append(samples, ReviewSample{
			ID:         fmt.Sprintf("mock-%04d", i+1),
			Source:     "mock",
			OldScore:   round3(old),
			NewScore:   round3(newScore),
			OldVersion: cfg.OldVersion,
			NewVersion: cfg.NewVersion,
			Confidence: confidence,
		})
	}
	return samples
}

// SeedStore populates an empty store with model versions, thresholds, mock
// reviews, and a small set of human labels. Existing data is left untouched.
func SeedStore(s *Store, cfg MockConfig) error {
	if len(s.Models.Versions) == 0 {
		s.Models.Versions = []ModelVersion{
			{ID: cfg.OldVersion, Name: "Review Model v1", Released: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Threshold: 0.5},
			{ID: cfg.NewVersion, Name: "Review Model v2", Released: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Threshold: 0.5},
		}
	}
	if len(s.Thresholds.Active) == 0 {
		s.Thresholds.Active = map[string]float64{
			cfg.OldVersion: 0.5,
			cfg.NewVersion: 0.5,
		}
	}
	if len(s.Reviews.Samples) == 0 {
		s.Reviews.Samples = GenerateMockSamples(cfg)
	}
	if len(s.Labels.Labels) == 0 {
		labels := make([]HumanLabel, 0, 10)
		for i, smp := range s.Reviews.Samples {
			if i%12 != 0 {
				continue
			}
			labels = append(labels, HumanLabel{
				SampleID: smp.ID,
				Label:    decision(smp.OldScore, 0.5),
				By:       "human-audit",
			})
		}
		s.Labels.Labels = labels
	}
	return s.SaveAll()
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round3(v float64) float64 {
	return float64(int(v*1000+0.5)) / 1000
}
