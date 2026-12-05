package experiment_test

import (
	"fmt"
	"testing"

	"abquality/internal/experiment"
	"abquality/internal/mock"
	"abquality/internal/store"
)

// scriptedDownstream returns fixed values so guardrail behavior is testable
// without relying on the random mock.
type scriptedDownstream struct {
	treatmentLatency float64
	controlLatency   float64
	treatmentError   bool
}

func (d scriptedDownstream) Invoke(c mock.Call) (mock.Result, error) {
	if c.Group == string(experiment.GroupTreatment) {
		return mock.Result{LatencyMS: d.treatmentLatency, IsError: d.treatmentError,
			IsSuccess: !d.treatmentError, Status: "processed"}, nil
	}
	return mock.Result{LatencyMS: d.controlLatency, IsSuccess: true, Status: "processed"}, nil
}

func guardrailSpec(id string) experiment.ExperimentSpec {
	return experiment.ExperimentSpec{
		ID: id, ModelVersion: "m", ConfigVersion: "c", SampleVersion: "s",
		AnomalyRateLimit: 0.9,
		Metrics: []experiment.MetricSpec{
			{Name: "latency", Type: experiment.MetricLatency, Primary: true,
				Alpha: 0.05, Beta: 0.2, MDE: 1, SigmaSD: 1},
			{Name: "error", Type: experiment.MetricErrorRate,
				Alpha: 0.05, Beta: 0.2, MDE: 0.02},
		},
	}
}

func runToFixedSample(t *testing.T, engine *experiment.Engine, id string, required int) {
	t.Helper()
	for i := 0; i < required*2; i++ {
		if _, err := engine.Ingest(id, experiment.IngestRequest{
			SubjectID: fmt.Sprintf("sub-%05d", i),
			Caller:    "svc", Scenario: "search",
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGuardrailRegressionBlocksWin(t *testing.T) {
	repo, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Great latency win, but every treatment call errors.
	engine := experiment.NewEngine(repo, scriptedDownstream{
		controlLatency: 100, treatmentLatency: 50, treatmentError: true,
	})
	st, err := engine.Create(guardrailSpec("guard"))
	if err != nil {
		t.Fatal(err)
	}
	required := st.Spec.Metrics[1].RequiredPerGroup
	runToFixedSample(t, engine, st.Spec.ID, required)

	receipt, err := engine.Evaluate(st.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.DeclaredWinner != "" {
		t.Fatalf("winner declared despite guardrail regression: %+v", receipt)
	}
	if receipt.StopReason != experiment.StopNoSignificance {
		t.Fatalf("reason = %q, want no_significance", receipt.StopReason)
	}
}

func TestPrimaryWinWithoutGuardrailRegressionDeclaresWinner(t *testing.T) {
	repo, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine := experiment.NewEngine(repo, scriptedDownstream{
		controlLatency: 100, treatmentLatency: 50, treatmentError: false,
	})
	st, err := engine.Create(guardrailSpec("win"))
	if err != nil {
		t.Fatal(err)
	}
	required := st.Spec.Metrics[1].RequiredPerGroup
	runToFixedSample(t, engine, st.Spec.ID, required)

	receipt, err := engine.Evaluate(st.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.DeclaredWinner != experiment.GroupTreatment {
		t.Fatalf("winner = %q, want treatment", receipt.DeclaredWinner)
	}
	if receipt.StopReason != experiment.StopWinDeclared {
		t.Fatalf("reason = %q, want win_declared", receipt.StopReason)
	}
}
