package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Snapshot is the durable JSON artifact produced after validation.
type Snapshot struct {
	Task             string            `json:"task"`
	Version          string            `json:"version"`
	GeneratedAt      time.Time         `json:"generated_at"`
	SampleCount      int               `json:"sample_count"`
	Threshold        ThresholdSnapshot `json:"threshold"`
	Calibration      Calibration       `json:"calibration"`
	ValidationChecks []string          `json:"validation_checks"`
	DecisionCount    int               `json:"decision_count"`
	OpenReviewItems  int               `json:"open_review_items"`
}

// validateSnapshot runs the consistency checks required before a JSON
// snapshot may be written: sample counts must meet the threshold
// snapshot's minimum and bin counts must be internally consistent.
func validateSnapshot(cal Calibration, thr ThresholdSnapshot) ([]string, error) {
	var checks []string
	if thr.ID == "" {
		return nil, fmt.Errorf("threshold snapshot missing")
	}
	checks = append(checks, fmt.Sprintf("threshold_snapshot=%s pass=%.2f min_samples=%d", thr.ID, thr.PassThreshold, thr.MinSamples))
	if cal.Total < thr.MinSamples {
		return nil, fmt.Errorf("%w: have %d, need %d", errInsufficientSamples, cal.Total, thr.MinSamples)
	}
	checks = append(checks, fmt.Sprintf("sample_count=%d >= min_samples=%d", cal.Total, thr.MinSamples))
	sum := 0
	for _, b := range cal.Bins {
		if b.Correct > b.Count {
			return nil, fmt.Errorf("bin [%.1f,%.1f): correct %d exceeds count %d", b.Lower, b.Upper, b.Correct, b.Count)
		}
		sum += b.Count
	}
	if sum != cal.Total {
		return nil, fmt.Errorf("bin counts %d do not add up to total %d", sum, cal.Total)
	}
	checks = append(checks, fmt.Sprintf("bin_counts_consistent total=%d", sum))
	return checks, nil
}

// writeSnapshot validates and atomically writes the JSON snapshot file,
// returning its path.
func (s *store) writeSnapshot(dir, task, version string) (string, Snapshot, error) {
	s.mu.Lock()
	cal := buildCalibration(task, version, s.samples)
	thr := s.currentThreshold(task, version)
	decisions := 0
	openReviews := 0
	for _, d := range s.decisions {
		if d.Task == task && d.Version == version {
			decisions++
		}
	}
	for _, r := range s.review {
		if r.Task == task && r.Version == version && r.Open {
			openReviews++
		}
	}
	s.mu.Unlock()

	checks, err := validateSnapshot(cal, thr)
	if err != nil {
		return "", Snapshot{}, err
	}
	snap := Snapshot{
		Task:             task,
		Version:          version,
		GeneratedAt:      time.Now().UTC(),
		SampleCount:      cal.Total,
		Threshold:        thr,
		Calibration:      cal,
		ValidationChecks: checks,
		DecisionCount:    decisions,
		OpenReviewItems:  openReviews,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", Snapshot{}, err
	}
	name := fmt.Sprintf("%s-%s-%s.json", sanitize(task), sanitize(version), snap.GeneratedAt.Format("20060102T150405Z"))
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", Snapshot{}, err
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", Snapshot{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", Snapshot{}, err
	}
	return path, snap, nil
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '_'
		}
	}, s)
}
