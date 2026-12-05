package calibration

import "testing"

func pairedSamples(n int, oldV, newV string) []ReviewSample {
	out := make([]ReviewSample, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, ReviewSample{
			ID:         "s" + string(rune('a'+i%26)) + string(rune('0'+i/26)),
			Source:     "mock",
			OldScore:   0.6,
			NewScore:   0.62,
			OldVersion: oldV,
			NewVersion: newV,
			Confidence: "high",
		})
	}
	return out
}

func TestReportObserveOnlyBelowMinSamples(t *testing.T) {
	r := BuildReport(pairedSamples(MinSampleSize-1, "v1", "v2"), "v1", "v2", 0.5, 0.5)
	if !r.ObserveOnly {
		t.Fatalf("expected observe-only with %d samples", r.SampleSize)
	}
	if r.SampleSize != MinSampleSize-1 {
		t.Fatalf("sample size = %d", r.SampleSize)
	}
}

func TestReportDriftAndApplicableRange(t *testing.T) {
	samples := pairedSamples(40, "v1", "v2")
	for i := range samples {
		// New scores land in bucket 6 with a strong upward drift.
		samples[i].OldScore = 0.40
		samples[i].NewScore = 0.65
	}
	r := BuildReport(samples, "v1", "v2", 0.5, 0.5)
	if r.ObserveOnly {
		t.Fatal("should not be observe-only at 40 samples")
	}
	b := r.Buckets[6]
	if !b.Drifted {
		t.Fatalf("bucket 6 drift %.3f not flagged", b.Drift)
	}
	if !r.Applicable || r.ApplicableLo != 0.6 || r.ApplicableHi != 0.7 {
		t.Fatalf("applicable range = [%v,%v) ok=%v", r.ApplicableLo, r.ApplicableHi, r.Applicable)
	}
}

func TestDisputedSamplesCarrySource(t *testing.T) {
	samples := []ReviewSample{
		{ID: "flip", Source: "mock", OldScore: 0.7, NewScore: 0.3, OldVersion: "v1", NewVersion: "v2", Confidence: "high"},
		{ID: "lowc", Source: "human-audit", OldScore: 0.6, NewScore: 0.6, OldVersion: "v1", NewVersion: "v2", Confidence: "low"},
		{ID: "fine", Source: "mock", OldScore: 0.6, NewScore: 0.62, OldVersion: "v1", NewVersion: "v2", Confidence: "high"},
	}
	r := BuildReport(samples, "v1", "v2", 0.5, 0.5)
	if len(r.DisputedSamples) != 2 {
		t.Fatalf("disputed = %d, want 2", len(r.DisputedSamples))
	}
	byID := map[string]DisputedSample{}
	for _, d := range r.DisputedSamples {
		byID[d.SampleID] = d
	}
	if byID["flip"].Reason != "decision-flip" || byID["flip"].Source != "mock" {
		t.Fatalf("flip dispute = %+v", byID["flip"])
	}
	if byID["lowc"].Reason != "low-confidence" || byID["lowc"].Source != "human-audit" {
		t.Fatalf("lowc dispute = %+v", byID["lowc"])
	}
}
