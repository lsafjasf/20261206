package board

import (
	"fmt"
	"sort"
)

// Compare checks whether two models' scores are comparable under the
// given eval version and refusal policy. Scores are comparable only
// when samples overlap sufficiently, and eval version and refusal
// policy match (both are pinned by the caller, so mismatches surface
// as one side having no records at all).
func (s *Store) Compare(modelA, modelB, evalVersion string, policy RefusalPolicy) Comparison {
	cmp := Comparison{ModelA: modelA, ModelB: modelB}

	if !s.HasModel(modelA) {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailUnknownModel,
			Message: fmt.Sprintf("model %q has no score records; refusing to backfill default scores", modelA),
		})
	}
	if !s.HasModel(modelB) {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailUnknownModel,
			Message: fmt.Sprintf("model %q has no score records; refusing to backfill default scores", modelB),
		})
	}

	recA := s.recordsFor(modelA, evalVersion, policy)
	recB := s.recordsFor(modelB, evalVersion, policy)

	if s.HasModel(modelA) && len(recA) == 0 {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailEvalVersionMismatch,
			Message: fmt.Sprintf("model %q has no records for eval_version=%q refusal_policy=%q", modelA, evalVersion, policy),
		})
	}
	if s.HasModel(modelB) && len(recB) == 0 {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailEvalVersionMismatch,
			Message: fmt.Sprintf("model %q has no records for eval_version=%q refusal_policy=%q", modelB, evalVersion, policy),
		})
	}

	setA := map[string]float64{}
	catA := map[string]bool{}
	for _, r := range recA {
		setA[r.SampleID] = r.Score
		if sm, ok := s.Samples[r.SampleID]; ok {
			catA[sm.Category] = true
		}
	}
	setB := map[string]float64{}
	catB := map[string]bool{}
	for _, r := range recB {
		setB[r.SampleID] = r.Score
		if sm, ok := s.Samples[r.SampleID]; ok {
			catB[sm.Category] = true
		}
	}

	for id := range setA {
		if _, ok := setB[id]; ok {
			cmp.CommonSamples = append(cmp.CommonSamples, id)
		} else {
			cmp.MissingForB = append(cmp.MissingForB, id)
		}
	}
	for id := range setB {
		if _, ok := setA[id]; !ok {
			cmp.MissingForA = append(cmp.MissingForA, id)
		}
	}
	for c := range catA {
		if !catB[c] {
			cmp.MissingCatsForB = append(cmp.MissingCatsForB, c)
		}
	}
	for c := range catB {
		if !catA[c] {
			cmp.MissingCatsForA = append(cmp.MissingCatsForA, c)
		}
	}
	sort.Strings(cmp.CommonSamples)
	sort.Strings(cmp.MissingForA)
	sort.Strings(cmp.MissingForB)
	sort.Strings(cmp.MissingCatsForA)
	sort.Strings(cmp.MissingCatsForB)

	if len(cmp.CommonSamples) == 0 && len(cmp.Failures) == 0 {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailNoCommonSamples,
			Message: "models share no common samples under this eval version and refusal policy",
		})
	} else if len(cmp.CommonSamples) < s.MinOverlap {
		cmp.Failures = append(cmp.Failures, Failure{
			Code:    FailInsufficientOverlap,
			Message: fmt.Sprintf("common samples %d below required minimum %d", len(cmp.CommonSamples), s.MinOverlap),
		})
	}

	cmp.Comparable = len(cmp.Failures) == 0
	return cmp
}
