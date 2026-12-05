package mock_test

import (
	"fmt"
	"testing"

	"abquality/internal/mock"
)

func TestInvokeDeterministicForFixedCoordinates(t *testing.T) {
	src := mock.NewSource("fixed-seed", 0)
	call := mock.Call{ExperimentID: "e", SubjectID: "u-7", Scenario: "search", Group: "control"}
	r1, err := src.Invoke(call)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := src.Invoke(call)
	if err != nil {
		t.Fatal(err)
	}
	if r1.LatencyMS != r2.LatencyMS || r1.IsError != r2.IsError || r1.Anomaly != r2.Anomaly {
		t.Fatalf("mock output not deterministic: %+v vs %+v", r1, r2)
	}
	if r1.Status != "processed" {
		t.Fatalf("status = %q, want processed", r1.Status)
	}
}

func TestFailureRateProducesRetainedFailures(t *testing.T) {
	src := mock.NewSource("seed", 1.0)
	_, err := src.Invoke(mock.Call{ExperimentID: "e", SubjectID: "u", Scenario: "homepage"})
	if err == nil {
		t.Fatal("expected flaky failure at failureRate=1")
	}
}

func TestTreatmentShiftsLatency(t *testing.T) {
	src := mock.NewSource("latency-seed", 0)
	var cSum, tSum float64
	const n = 200
	for i := 0; i < n; i++ {
		base := mock.Call{ExperimentID: "e", SubjectID: fmt.Sprintf("subject-%04d", i),
			Scenario: "checkout"}
		c, err := src.Invoke(base)
		if err != nil {
			t.Fatal(err)
		}
		base.Group = "treatment"
		tr, err := src.Invoke(base)
		if err != nil {
			t.Fatal(err)
		}
		cSum += c.LatencyMS
		tSum += tr.LatencyMS
	}
	if tSum >= cSum {
		t.Fatalf("expected lower treatment latency on average: control=%.1f treatment=%.1f", cSum, tSum)
	}
}
