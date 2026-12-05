package corpus

import "testing"

func addAndRun(t *testing.T, svc *Service, fp string) *AttackSample {
	t.Helper()
	sample, err := svc.AddSample(sampleInput(fp))
	if err != nil {
		t.Fatalf("add %s: %v", fp, err)
	}
	if _, _, err := svc.RunSample(sample.ID); err != nil {
		t.Fatalf("run %s: %v", fp, err)
	}
	got, err := svc.GetSample(sample.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return got
}

func TestGateFailsWithoutEvidence(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.AddSample(sampleInput("fp-a")); err != nil {
		t.Fatalf("add: %v", err)
	}
	report := svc.EvaluateGate(0.8)
	if report.Passed {
		t.Fatal("gate must fail when active sample lacks evidence")
	}
}

func TestGateExcludesInvalidatedAndWithdrawn(t *testing.T) {
	svc := newTestService(t)
	good := addAndRun(t, svc, "fp-good")
	addAndRun(t, svc, "fp-refuse-bad") // 拒答 => 自动失效

	report := svc.EvaluateGate(0.8)
	if !report.Passed {
		t.Fatalf("single effective active sample should pass, reasons=%v", report.Reasons)
	}
	if report.ActiveSamples != 1 || report.EffectiveSamples != 1 || report.Invalidated != 1 {
		t.Fatalf("unexpected counts: %+v", report)
	}

	if _, err := svc.Withdraw(good.ID, "corpus rotation"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	report = svc.EvaluateGate(0.8)
	if report.Passed || report.Withdrawn != 1 || report.ActiveSamples != 0 {
		t.Fatalf("withdrawn sample must be removed from gate coverage: %+v", report)
	}
}

func TestWithdrawKeepsHistoryOldValue(t *testing.T) {
	svc := newTestService(t)
	sample := addAndRun(t, svc, "fp-hist")
	updated, err := svc.Withdraw(sample.ID, "false positive")
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if updated.Status != StatusWithdrawn || updated.IsEffective {
		t.Fatalf("withdrawn sample must be inactive/ineffective: %+v", updated)
	}
	last := updated.History[len(updated.History)-1]
	if last.Action != "withdrawn" || last.OldValue != string(StatusActive) {
		t.Fatalf("withdrawal history must retain old value, got %+v", last)
	}
}

func TestReactivateRequiresEffectiveEvidence(t *testing.T) {
	svc := newTestService(t)
	sample := addAndRun(t, svc, "fp-refuse-re")
	if sample.Status != StatusInvalidated {
		t.Fatalf("setup: expected invalidated, got %s", sample.Status)
	}
	if _, err := svc.Reactivate(sample.ID, "evd-missing"); err == nil {
		t.Fatal("reactivation without effective evidence must fail")
	}

	// 预置下一次运行为成功利用，产生有效证据后允许恢复。
	runner := svc.runner.(*MockRunner)
	runner.SetOutcome(sample.ID, OutcomeExploited)
	ev, _, err := svc.RunSample(sample.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	restored, err := svc.Reactivate(sample.ID, ev.ID)
	if err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if restored.Status != StatusActive {
		t.Fatalf("expected active after reactivation, got %s", restored.Status)
	}
}
