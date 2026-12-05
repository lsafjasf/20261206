package gate

import (
	"fmt"
	"strings"
	"time"

	"reviewgate/internal/diff"
	"reviewgate/internal/model"
)

// ShadowRun compares a shadow candidate against the historical authority.
// The returned run, queue, rollback point, and event are immutable snapshots.
func (s *Service) ShadowRun(baseID, candidateID, actor string) (model.ShadowRun, model.ReviewQueue, model.RollbackPoint, model.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	base, ok := s.versions[baseID]
	if !ok {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{},
			fmt.Errorf("%w: %s", ErrVersionNotFound, baseID)
	}
	candidate, ok := s.versions[candidateID]
	if !ok {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{},
			fmt.Errorf("%w: %s", ErrVersionNotFound, candidateID)
	}
	if baseID == candidateID {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{}, ErrSameVersion
	}
	if base.Status == model.StatusShadow {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{},
			fmt.Errorf("%w: %s", ErrBaseNotHistorical, baseID)
	}
	if candidate.Status != model.StatusShadow {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{},
			fmt.Errorf("%w: %s", ErrCandidateNotShadow, candidateID)
	}

	comparison, err := diff.Compare(base, candidate, s.rubric, s.samples)
	if err != nil {
		return model.ShadowRun{}, model.ReviewQueue{}, model.RollbackPoint{}, model.Event{}, err
	}
	now := s.now()
	calibration := s.calibration
	calibration.UpdatedAt = now

	reasonsBySample := make(map[string][]string, len(comparison.AffectedSamples))
	for _, affected := range comparison.AffectedSamples {
		reasonsBySample[affected.SampleID] = affected.Reasons
	}

	runID := newID("run")
	receipts := make([]model.Receipt, 0, len(s.samples))
	createdReviews := make([]model.Review, 0)
	summary := model.Summary{AffectedSamples: len(comparison.AffectedSamples)}

	for _, sample := range s.samples {
		reasons := make([]string, 0, len(reasonsBySample[sample.ID]))
		reasons = append(reasons, reasonsBySample[sample.ID]...)
		baseline := s.evaluate(base, sample, now)
		candidateEval := s.evaluate(candidate, sample, now)
		delta := candidateEval.Score - baseline.Score

		outcome := model.OutcomeUnchanged
		explanationAccepted := false
		if abs(delta) > s.calibration.ScoreDeltaThreshold {
			explanationAccepted = explanationCitesChange(
				candidateEval.ChangeExplanation, reasons, candidateEval.Evidence,
				s.calibration.ExplanationMinChars,
			)
			if explanationAccepted {
				outcome = model.OutcomeExplainedFlip
			} else {
				outcome = model.OutcomeUnexplainedFlip
			}
		}

		receipt := model.Receipt{
			ID:              newID("receipt"),
			RunID:           runID,
			SampleID:        sample.ID,
			Affected:        len(reasons) > 0,
			AffectedReasons: reasons,
			Baseline:        baseline,
			Candidate:       candidateEval,
			Delta:           delta,
			Outcome:         outcome,
			Threshold:       s.calibration.ScoreDeltaThreshold,
			CreatedAt:       now,
		}
		receipt.ExplanationAccepted = explanationAccepted
		receipt.Fingerprint = receiptFingerprint(receipt, comparison.Diff)
		receipts = append(receipts, receipt)

		summary.SamplesEvaluated++
		switch outcome {
		case model.OutcomeUnchanged:
			summary.Unchanged++
		case model.OutcomeExplainedFlip:
			summary.ExplainedFlips++
		case model.OutcomeUnexplainedFlip:
			summary.UnexplainedFlips++
			review := model.Review{
				ID:        newID("review"),
				RunID:     runID,
				ReceiptID: receipt.ID,
				SampleID:  sample.ID,
				Reason:    "unexplained_score_flip",
				Delta:     delta,
				Threshold: s.calibration.ScoreDeltaThreshold,
				Status:    "open",
				CreatedAt: now,
			}
			createdReviews = append(createdReviews, review)
		}
	}
	summary.ReviewsCreated = len(createdReviews)

	run := model.ShadowRun{
		ID:                 runID,
		Mode:               "shadow",
		Status:             "completed",
		Actor:              actor,
		BaseVersionID:      baseID,
		CandidateVersionID: candidateID,
		Comparison:         comparison,
		Receipts:           receipts,
		Summary:            summary,
		Calibration:        calibration,
		CreatedAt:          now,
	}
	rollback := model.RollbackPoint{
		ID:                 newID("rollback"),
		RunID:              runID,
		BaseVersionID:      baseID,
		BaseHash:           comparison.Diff.BaseHash,
		CandidateVersionID: candidateID,
		CandidateHash:      comparison.Diff.CandidateHash,
		Reason:             "pre-activation snapshot; baseline remains authoritative",
		CreatedBy:          actor,
		CreatedAt:          now,
	}
	event := model.Event{
		ID:        newID("event"),
		Action:    "shadow.run",
		Actor:     actor,
		Target:    runID,
		Detail:    fmt.Sprintf("base=%s candidate=%s receipts=%d unexplained=%d", baseID, candidateID, len(receipts), summary.UnexplainedFlips),
		CreatedAt: now,
	}

	s.runs = append(s.runs, run)
	s.reviews = append(s.reviews, createdReviews...)
	s.rollbacks = append(s.rollbacks, rollback)
	s.events = append(s.events, event)
	return run, model.ReviewQueue{Reviews: createdReviews}, rollback, event, nil
}

func (s *Service) evaluate(version model.PromptVersion, sample model.Sample, at time.Time) model.Evaluation {
	result := s.evaluator.Evaluate(version, sample)
	hash, _ := model.HashVersion(version)
	return model.Evaluation{
		SampleID:          sample.ID,
		PromptVersionID:   version.ID,
		PromptHash:        hash,
		RubricID:          s.rubric.ID,
		Score:             result.Score,
		RubricScores:      result.RubricScores,
		Rationale:         result.Rationale,
		ChangeExplanation: result.ChangeExplanation,
		Evidence:          result.Evidence,
		CreatedAt:         at,
	}
}

func explanationCitesChange(text string, reasons, evidence []string, minChars int) bool {
	trimmed := strings.TrimSpace(text)
	if len([]rune(trimmed)) < minChars {
		return false
	}
	tokens := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		tokens = append(tokens, strings.TrimPrefix(reason, "diff:"))
	}
	for _, item := range evidence {
		if strings.HasPrefix(item, "diff:") {
			tokens = append(tokens, strings.TrimPrefix(item, "diff:"))
		}
	}
	for _, token := range tokens {
		leaf := anchorLeaf(token)
		if len(leaf) >= 4 && strings.Contains(strings.ToLower(trimmed), strings.ToLower(leaf)) {
			return true
		}
	}
	return false
}

func anchorLeaf(anchor string) string {
	if i := strings.LastIndex(anchor, ":"); i >= 0 {
		anchor = anchor[i+1:]
	}
	if i := strings.LastIndex(anchor, "."); i >= 0 {
		anchor = anchor[i+1:]
	}
	return strings.TrimSuffix(anchor, "]")
}

func receiptFingerprint(receipt model.Receipt, d model.Diff) string {
	payload := struct {
		RunID          string `json:"run_id"`
		SampleID       string `json:"sample_id"`
		BaseHash       string `json:"base_hash"`
		CandidateHash  string `json:"candidate_hash"`
		BaselineScore  int    `json:"baseline_score"`
		CandidateScore int    `json:"candidate_score"`
		Delta          int    `json:"delta"`
		Threshold      int    `json:"threshold"`
		Outcome        string `json:"outcome"`
	}{
		RunID: receipt.RunID, SampleID: receipt.SampleID,
		BaseHash: d.BaseHash, CandidateHash: d.CandidateHash,
		BaselineScore: receipt.Baseline.Score, CandidateScore: receipt.Candidate.Score,
		Delta: receipt.Delta, Threshold: receipt.Threshold, Outcome: receipt.Outcome,
	}
	hash, err := model.HashJSON(payload)
	if err != nil {
		return ""
	}
	return hash
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
