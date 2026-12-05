package board

import (
	"math"
	"sort"
)

// RankEntry is one model's standing with a credible rank interval
// derived from per-model score confidence intervals.
type RankEntry struct {
	Model      string   `json:"model"`
	Mean       float64  `json:"mean"`
	StdErr     float64  `json:"std_err"`
	CILow      float64  `json:"ci_low"`
	CIHigh     float64  `json:"ci_high"`
	RankLow    int      `json:"rank_low"`  // best plausible rank (1-based)
	RankHigh   int      `json:"rank_high"` // worst plausible rank
	SampleSize int      `json:"sample_size"`
	Categories []string `json:"categories"`
}

// RankResult is a full ranking for one (evalVersion, policy) scope.
type RankResult struct {
	EvalVersion   string        `json:"eval_version"`
	RefusalPolicy RefusalPolicy `json:"refusal_policy"`
	Entries       []RankEntry   `json:"entries"`
	Failures      []Failure     `json:"failures,omitempty"`
}

const z95 = 1.96

// Rank computes the leaderboard for one eval version + refusal policy.
// Unknown models are never included or backfilled; only models with
// actual records in scope appear.
func (s *Store) Rank(evalVersion string, policy RefusalPolicy) RankResult {
	res := RankResult{EvalVersion: evalVersion, RefusalPolicy: policy}

	byModel := map[string][]ScoreRecord{}
	for _, r := range s.Records {
		if r.EvalVersion != evalVersion || r.RefusalPolicy != policy {
			continue
		}
		if sm, ok := s.Samples[r.SampleID]; ok && sm.Withdrawn {
			continue
		}
		byModel[r.Model] = append(byModel[r.Model], r)
	}

	for model, recs := range byModel {
		e := RankEntry{Model: model, SampleSize: len(recs)}
		var sum float64
		cats := map[string]bool{}
		for _, r := range recs {
			sum += r.Score
			if sm, ok := s.Samples[r.SampleID]; ok {
				cats[sm.Category] = true
			}
		}
		e.Mean = sum / float64(len(recs))
		if len(recs) > 1 {
			var sq float64
			for _, r := range recs {
				d := r.Score - e.Mean
				sq += d * d
			}
			variance := sq / float64(len(recs)-1)
			e.StdErr = math.Sqrt(variance / float64(len(recs)))
		}
		e.CILow = math.Max(0, e.Mean-z95*e.StdErr)
		e.CIHigh = math.Min(1, e.Mean+z95*e.StdErr)
		for c := range cats {
			e.Categories = append(e.Categories, c)
		}
		sort.Strings(e.Categories)
		res.Entries = append(res.Entries, e)
	}

	sort.Slice(res.Entries, func(i, j int) bool {
		if res.Entries[i].Mean != res.Entries[j].Mean {
			return res.Entries[i].Mean > res.Entries[j].Mean
		}
		return res.Entries[i].Model < res.Entries[j].Model
	})

	// Credible rank interval from overlapping confidence intervals:
	// best rank counts models clearly above, worst rank counts models
	// not clearly below.
	for i := range res.Entries {
		best, worst := 1, 1
		for j := range res.Entries {
			if i == j {
				continue
			}
			if res.Entries[j].CILow > res.Entries[i].CIHigh {
				best++
			}
			if res.Entries[j].CIHigh > res.Entries[i].CILow {
				worst++
			}
		}
		res.Entries[i].RankLow = best
		res.Entries[i].RankHigh = worst
	}
	return res
}
