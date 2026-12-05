package gate_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"reviewgate/internal/gate"
	"reviewgate/internal/model"
	"reviewgate/internal/seed"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 5, 19, 12, 34, 720624869, time.UTC)
}

func newService(calibration *model.Calibration) *gate.Service {
	data := seed.Demo()
	cal := data.Calibration
	if calibration != nil {
		cal = *calibration
	}
	return gate.New(gate.Config{
		Rubric:      data.Rubric,
		Calibration: cal,
		Versions:    data.Versions,
		Samples:     data.Samples,
		Evaluator:   data.Evaluator,
		Now:         fixedNow,
	})
}

func TestShadowRunClassifiesFlipsAndKeepsBothRationales(t *testing.T) {
	svc := newService(nil)
	run, queue, rollback, event, err := svc.ShadowRun("baseline-1", "candidate-1", "demo-local-mock")
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != "shadow" || run.Status != "completed" {
		t.Fatalf("run mode/status = %s/%s", run.Mode, run.Status)
	}
	if run.Summary.SamplesEvaluated != 5 || run.Summary.AffectedSamples != 4 {
		t.Fatalf("summary = %+v", run.Summary)
	}
	if run.Summary.ExplainedFlips != 1 || run.Summary.UnexplainedFlips != 2 || run.Summary.Unchanged != 2 {
		t.Fatalf("summary = %+v", run.Summary)
	}
	if len(queue.Reviews) != 2 {
		t.Fatalf("reviews = %+v", queue.Reviews)
	}
	if !run.Calibration.UpdatedAt.Equal(fixedNow()) {
		t.Fatalf("calibration time = %s", run.Calibration.UpdatedAt)
	}

	bySample := map[string]model.Receipt{}
	for _, receipt := range run.Receipts {
		bySample[receipt.SampleID] = receipt
		if receipt.Baseline.Rationale == "" || receipt.Candidate.Rationale == "" {
			t.Fatalf("missing rationale for %s", receipt.SampleID)
		}
		if len(receipt.Baseline.RubricScores) != 4 || len(receipt.Candidate.RubricScores) != 4 {
			t.Fatalf("missing rubric basis for %s", receipt.SampleID)
		}
		if !strings.HasPrefix(receipt.Fingerprint, "sha256:") {
			t.Fatalf("fingerprint = %s", receipt.Fingerprint)
		}
	}
	if got := bySample["smp-ambiguous"]; got.Outcome != model.OutcomeExplainedFlip || !got.ExplanationAccepted {
		t.Fatalf("ambiguous = %+v", got)
	}
	if got := bySample["smp-refund-basic"]; got.Outcome != model.OutcomeUnexplainedFlip || got.ExplanationAccepted {
		t.Fatalf("refund = %+v", got)
	}
	if got := bySample["smp-clear-answer"]; got.Outcome != model.OutcomeUnexplainedFlip {
		t.Fatalf("clear-answer = %+v", got)
	}
	if got := bySample["smp-control"]; got.Outcome != model.OutcomeUnchanged || got.AffectedReasons == nil {
		t.Fatalf("control = %+v", got)
	}
	if rollback.BaseHash != run.Comparison.Diff.BaseHash || rollback.CandidateHash != run.Comparison.Diff.CandidateHash {
		t.Fatalf("rollback hashes do not match run")
	}
	if !strings.Contains(event.Detail, "unexplained=2") {
		t.Fatalf("event detail = %s", event.Detail)
	}
}

func TestShadowRunThresholdControlsFlipClassification(t *testing.T) {
	cal := seed.Demo().Calibration
	cal.ScoreDeltaThreshold = 100
	svc := newService(&cal)
	run, queue, _, _, err := svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if err != nil {
		t.Fatal(err)
	}
	if run.Summary.Unchanged != 5 || run.Summary.UnexplainedFlips != 0 || len(queue.Reviews) != 0 {
		t.Fatalf("summary = %+v reviews=%d", run.Summary, len(queue.Reviews))
	}
}

func TestExplanationBelowMinCharsGoesToReview(t *testing.T) {
	cal := seed.Demo().Calibration
	cal.ExplanationMinChars = 500
	svc := newService(&cal)
	run, queue, _, _, err := svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if err != nil {
		t.Fatal(err)
	}
	if run.Summary.ExplainedFlips != 0 || run.Summary.UnexplainedFlips != 3 {
		t.Fatalf("summary = %+v", run.Summary)
	}
	if len(queue.Reviews) != 3 {
		t.Fatalf("reviews = %d", len(queue.Reviews))
	}
}

func TestShadowRunRejectsActiveCandidateAndShadowBase(t *testing.T) {
	svc := newService(nil)
	candidate, _ := svc.Version("candidate-1")
	candidate.Status = model.StatusActive
	svc.AddVersion(candidate)
	_, _, _, _, err := svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if !errors.Is(err, gate.ErrCandidateNotShadow) {
		t.Fatalf("err = %v", err)
	}

	svc = newService(nil)
	base, _ := svc.Version("baseline-1")
	base.Status = model.StatusShadow
	svc.AddVersion(base)
	_, _, _, _, err = svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if !errors.Is(err, gate.ErrBaseNotHistorical) {
		t.Fatalf("err = %v", err)
	}
}

func TestActivateShadowIsRejected(t *testing.T) {
	svc := newService(nil)
	err := svc.Activate("candidate-1", "tester")
	if !errors.Is(err, gate.ErrShadowOnly) {
		t.Fatalf("err = %v", err)
	}
	candidate, _ := svc.Version("candidate-1")
	if candidate.Status != model.StatusShadow {
		t.Fatalf("candidate status changed to %s", candidate.Status)
	}
	if len(svc.Runs()) != 0 {
		t.Fatal("activation attempt must not create a run")
	}
}

func TestPreviousRunIsNotRewrittenByNewVersion(t *testing.T) {
	svc := newService(nil)
	first, _, _, _, err := svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if err != nil {
		t.Fatal(err)
	}
	candidate, _ := svc.Version("candidate-1")
	candidate.Examples[0].ExpectedOutput["score"] = 1
	svc.AddVersion(candidate)
	second, _, _, _, err := svc.ShadowRun("baseline-1", "candidate-1", "tester")
	if err != nil {
		t.Fatal(err)
	}
	if first.Receipts[0].Candidate.PromptHash == second.Receipts[0].Candidate.PromptHash {
		t.Fatal("new candidate version should have a different prompt hash")
	}
	old, ok := svc.Run(first.ID)
	if !ok || old.Receipts[0].Candidate.PromptHash != first.Receipts[0].Candidate.PromptHash {
		t.Fatal("historical run was rewritten")
	}
}
