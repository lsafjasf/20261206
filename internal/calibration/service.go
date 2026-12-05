package calibration

import (
	"errors"
	"fmt"
	"time"
)

// ErrObserveOnly is returned when a threshold change is attempted before the
// sample size reaches MinSampleSize.
var ErrObserveOnly = errors.New("sample size below minimum: observe-only mode, threshold change rejected")

// ErrUnknownVersion is returned for an unrecorded model version.
var ErrUnknownVersion = errors.New("unknown model version")

// Service wraps a Store with calibration business rules.
type Service struct {
	store *Store
}

func NewService(store *Store) *Service { return &Service{store: store} }

// Report builds the calibration report for an old->new version pair.
func (s *Service) Report(oldVersion, newVersion string) (Report, error) {
	oldT, ok := s.store.ActiveThreshold(oldVersion)
	if !ok {
		return Report{}, fmt.Errorf("%w: %s", ErrUnknownVersion, oldVersion)
	}
	newT, ok := s.store.ActiveThreshold(newVersion)
	if !ok {
		return Report{}, fmt.Errorf("%w: %s", ErrUnknownVersion, newVersion)
	}
	return BuildReport(s.store.Reviews.Samples, oldVersion, newVersion, oldT, newT), nil
}

// ChangeThreshold moves the active threshold for a version. Judgments made
// under the old threshold stay frozen in judgments.json; the change is only
// allowed once enough calibration samples exist, otherwise the version stays
// in observe-only mode.
func (s *Service) ChangeThreshold(version string, newThreshold float64) (ThresholdChange, error) {
	if newThreshold < 0 || newThreshold > 1 {
		return ThresholdChange{}, fmt.Errorf("threshold %.3f out of range [0,1]", newThreshold)
	}
	oldT, ok := s.store.ActiveThreshold(version)
	if !ok {
		return ThresholdChange{}, fmt.Errorf("%w: %s", ErrUnknownVersion, version)
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	sampleSize := countSamplesForVersion(s.store.Reviews.Samples, version)
	change := ThresholdChange{
		Version:      version,
		OldThreshold: oldT,
		NewThreshold: newThreshold,
		At:           time.Now().UTC(),
		SampleSize:   sampleSize,
	}
	if sampleSize < MinSampleSize {
		change.ObserveOnly = true
		return change, ErrObserveOnly
	}
	// Freeze judgments for every sample scored by this version under the old
	// threshold before activating the new one.
	preserved := s.freezeJudgmentsLocked(version, oldT)
	change.Preserved = preserved
	s.store.Thresholds.Active[version] = newThreshold
	s.store.Thresholds.History = append(s.store.Thresholds.History, change)
	if err := s.store.saveAllLocked(); err != nil {
		return ThresholdChange{}, err
	}
	return change, nil
}

// freezeJudgmentsLocked appends frozen decisions for samples of this version
// that do not already have a judgment under the current threshold.
func (s *Service) freezeJudgmentsLocked(version string, threshold float64) int {
	seen := map[string]bool{}
	for _, j := range s.store.Judgments.Judgments {
		if j.Version == version && j.Threshold == threshold {
			seen[j.SampleID] = true
		}
	}
	now := time.Now().UTC()
	added := 0
	for _, smp := range s.store.Reviews.Samples {
		score, ok := scoreForVersion(smp, version)
		if !ok || seen[smp.ID] {
			continue
		}
		s.store.Judgments.Judgments = append(s.store.Judgments.Judgments, Judgment{
			SampleID:  smp.ID,
			Version:   version,
			Score:     score,
			Threshold: threshold,
			Decision:  decision(score, threshold),
			At:        now,
		})
		added++
	}
	return added
}

func scoreForVersion(s ReviewSample, version string) (float64, bool) {
	switch version {
	case s.OldVersion:
		return s.OldScore, true
	case s.NewVersion:
		return s.NewScore, true
	}
	return 0, false
}

func countSamplesForVersion(samples []ReviewSample, version string) int {
	n := 0
	for _, s := range samples {
		if s.OldVersion == version || s.NewVersion == version {
			n++
		}
	}
	return n
}

// Judgments returns the frozen judgment log.
func (s *Service) Judgments() []Judgment { return s.store.Judgments.Judgments }

// Thresholds returns active thresholds and the change history.
func (s *Service) Thresholds() ThresholdFile { return s.store.Thresholds }
