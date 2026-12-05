package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type PairOutcome struct {
	PairID                   string   `json:"pairId"`
	JudgeID                  string   `json:"judgeId"`
	Status                   string   `json:"status"`
	StableAnswerID           string   `json:"stableAnswerId,omitempty"`
	StableModelID            string   `json:"stableModelId,omitempty"`
	StableModelName          string   `json:"stableModelName,omitempty"`
	AveragePreferredAnswerID string   `json:"averagePreferredAnswerId,omitempty"`
	AveragePreferredModelID  string   `json:"averagePreferredModelId,omitempty"`
	ReviewRequired           bool     `json:"reviewRequired"`
	ReviewCodes              []string `json:"reviewCodes,omitempty"`
	BiasFlags                []string `json:"biasFlags,omitempty"`
}

type Report struct {
	GeneratedAt        time.Time      `json:"generatedAt"`
	DataDir            string         `json:"dataDir"`
	Dedup              map[string]int `json:"dedup"`
	PairsTotal         int            `json:"pairsTotal"`
	EvaluationsTotal   int            `json:"evaluationsTotal"`
	Consistent         int            `json:"consistent"`
	Inconsistent       int            `json:"inconsistent"`
	MandatoryReviews   int            `json:"mandatoryReviews"`
	AdvisoryReviews    int            `json:"advisoryReviews"`
	LeasesTotal        int            `json:"leasesTotal"`
	LeaseConflictProbe []LeaseProbe   `json:"leaseConflictProbes"`
	PairOutcomes       []PairOutcome  `json:"pairOutcomes"`
	Check              CheckReport    `json:"check"`
}

func buildReport(res *PipelineResult, store *Store, check CheckReport) Report {
	answerModel := map[string]string{}
	for _, p := range res.Pairs {
		answerModel[p.A.ID] = p.A.ModelID
		answerModel[p.B.ID] = p.B.ModelID
	}
	names := map[string]string{}
	for _, idn := range seedIdentities() {
		names[idn.ModelID] = idn.Name
	}
	rep := Report{
		GeneratedAt:      time.Now(),
		DataDir:          store.dir,
		Dedup:            res.Dedup,
		PairsTotal:       len(res.Pairs),
		EvaluationsTotal: len(res.Reasons),
		LeasesTotal:      len(res.Leases),
	}
	rep.LeaseConflictProbe = append(rep.LeaseConflictProbe, res.Probe)
	for _, c := range res.Consistency {
		out := PairOutcome{
			PairID:         c.PairID,
			JudgeID:        c.JudgeID,
			Status:         c.Status,
			ReviewRequired: c.ReviewRequired,
			ReviewCodes:    c.ReviewCodes,
			BiasFlags:      c.BiasFlags,
		}
		if c.StableAnswerID != "" {
			out.StableAnswerID = c.StableAnswerID
			out.StableModelID = answerModel[c.StableAnswerID]
			out.StableModelName = names[out.StableModelID]
		}
		if c.AveragePreferredAnswerID != "" {
			out.AveragePreferredAnswerID = c.AveragePreferredAnswerID
			out.AveragePreferredModelID = answerModel[c.AveragePreferredAnswerID]
		}
		if c.Status == "consistent" {
			rep.Consistent++
		} else {
			rep.Inconsistent++
		}
		rep.PairOutcomes = append(rep.PairOutcomes, out)
	}
	for _, rv := range res.Reviews {
		if rv.Kind == "mandatory" {
			rep.MandatoryReviews++
		} else {
			rep.AdvisoryReviews++
		}
	}
	rep.Check = check
	return rep
}

func writeReport(path string, rep Report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
