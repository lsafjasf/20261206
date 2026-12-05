package board

import "sort"

// Store holds samples and score records in memory; JSON persistence
// lives in snapshot.go. All reads ignore withdrawn samples.
type Store struct {
	Samples map[string]Sample // by sample ID
	Records []ScoreRecord
	// MinOverlap is the minimum number of common samples required
	// for two models to be comparable.
	MinOverlap int
}

func NewStore() *Store {
	return &Store{Samples: map[string]Sample{}, MinOverlap: 1}
}

func (s *Store) AddSample(sm Sample) { s.Samples[sm.ID] = sm }

func (s *Store) AddRecord(r ScoreRecord) { s.Records = append(s.Records, r) }

// KnownModels returns sorted distinct model names.
func (s *Store) KnownModels() []string {
	seen := map[string]bool{}
	for _, r := range s.Records {
		seen[r.Model] = true
	}
	out := make([]string, 0, len(seen))
	for m := range seen {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// HasModel reports whether any score record exists for the model.
// Unknown models must never be backfilled with default scores.
func (s *Store) HasModel(model string) bool {
	for _, r := range s.Records {
		if r.Model == model {
			return true
		}
	}
	return false
}

// recordsFor returns active (non-withdrawn) records for a model under the
// given eval version and refusal policy.
func (s *Store) recordsFor(model, evalVersion string, policy RefusalPolicy) []ScoreRecord {
	var out []ScoreRecord
	for _, r := range s.Records {
		if r.Model != model || r.EvalVersion != evalVersion || r.RefusalPolicy != policy {
			continue
		}
		if sm, ok := s.Samples[r.SampleID]; ok && sm.Withdrawn {
			continue
		}
		out = append(out, r)
	}
	return out
}
