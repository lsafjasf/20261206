package main

import (
	"fmt"
	"strings"
	"time"
)

type Evaluation struct {
	PairID    string
	Direction string
	Verdict   string
	WinnerID  string
	Scores    map[string]float64
	Rationale string
	LeaseID   string
}

func evaluatePair(p Pair, j Judge, lm *LeaseManager) ([2]Evaluation, error) {
	var evals [2]Evaluation
	for i, dir := range []string{"forward", "reverse"} {
		presented := [2]Answer{p.A, p.B}
		if dir == "reverse" {
			presented = [2]Answer{p.B, p.A}
		}
		lease, err := lm.Acquire("pair:"+p.ID+":"+dir, "eval-worker", 30*time.Minute)
		if err != nil {
			return evals, fmt.Errorf("pair %s %s: %w", p.ID, dir, err)
		}
		v := j.Judge(p.Question, presented)
		ev := Evaluation{
			PairID:    p.ID,
			Direction: dir,
			Scores: map[string]float64{
				presented[0].ID: v.Scores[0],
				presented[1].ID: v.Scores[1],
			},
			Rationale: v.Rationale,
			LeaseID:   lease.ID,
		}
		switch v.Winner {
		case 0:
			ev.Verdict = "first"
			ev.WinnerID = presented[0].ID
		case 1:
			ev.Verdict = "second"
			ev.WinnerID = presented[1].ID
		default:
			ev.Verdict = "tie"
		}
		evals[i] = ev
		lm.Release(lease.ID)
	}
	return evals, nil
}

func reconcile(p Pair, fwd, rev Evaluation) ConsistencyRecord {
	rec := ConsistencyRecord{
		PairID:    p.ID,
		JudgeID:   p.JudgeID,
		BiasFlags: p.BiasFlags,
	}
	totals := map[string]float64{}
	for id, s := range fwd.Scores {
		totals[id] += s
	}
	for id, s := range rev.Scores {
		totals[id] += s
	}
	switch {
	case totals[p.A.ID] > totals[p.B.ID]:
		rec.AveragePreferredAnswerID = p.A.ID
	case totals[p.B.ID] > totals[p.A.ID]:
		rec.AveragePreferredAnswerID = p.B.ID
	}
	switch {
	case fwd.WinnerID == rev.WinnerID:
		rec.Status = "consistent"
		rec.StableAnswerID = fwd.WinnerID
	case fwd.WinnerID == "" || rev.WinnerID == "":
		rec.Status = "inconsistent"
		rec.ReviewRequired = true
		rec.ReviewCodes = []string{"verdict_tie_mismatch"}
		rec.Note = "正逆序结论在胜出与平局间不一致；平均分不能视为稳定偏好，需人工复核"
	default:
		rec.Status = "inconsistent"
		rec.ReviewRequired = true
		rec.ReviewCodes = []string{"order_verdict_flip"}
		rec.Note = "正逆序胜出者相反，疑似位置偏置；平均分不能视为稳定偏好，需人工复核"
	}
	return rec
}

func buildReviews(p Pair, rec ConsistencyRecord) []ManualReview {
	var out []ManualReview
	if rec.Status == "inconsistent" {
		out = append(out, ManualReview{
			ID:     "review-" + p.ID + "-mandatory",
			PairID: p.ID,
			Kind:   "mandatory",
			Codes:  rec.ReviewCodes,
			Reason: "正逆序结论分歧（" + strings.Join(rec.ReviewCodes, ",") + "），禁止以平均分定偏好",
			Status: "pending",
		})
		return out
	}
	if len(p.BiasFlags) > 0 {
		out = append(out, ManualReview{
			ID:     "review-" + p.ID + "-advisory",
			PairID: p.ID,
			Kind:   "advisory",
			Reason: "结论一致但存在偏置风险标记：" + joinFlags(p.BiasFlags),
			Status: "pending",
		})
	}
	return out
}

func reasonFromEval(p Pair, ev Evaluation) PreferenceReason {
	return PreferenceReason{
		ID:             "reason-" + p.ID + "-" + ev.Direction,
		PairID:         p.ID,
		Direction:      ev.Direction,
		JudgeID:        p.JudgeID,
		LeaseID:        ev.LeaseID,
		Verdict:        ev.Verdict,
		WinnerAnswerID: ev.WinnerID,
		Scores:         ev.Scores,
		Rationale:      ev.Rationale,
	}
}
