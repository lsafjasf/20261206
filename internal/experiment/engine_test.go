package experiment_test

import (
	"errors"
	"testing"

	"abquality/internal/experiment"
	"abquality/internal/mock"
	"abquality/internal/store"
)

func newTestEngine(t *testing.T, failureRate float64) (*experiment.Engine, *store.Store) {
	t.Helper()
	repo, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return experiment.NewEngine(repo, mock.NewSource("test-seed", failureRate)), repo
}

func baseSpec(id string) experiment.ExperimentSpec {
	return experiment.ExperimentSpec{
		ID: id, ModelVersion: "model-1", ConfigVersion: "config-1",
		SampleVersion: "sample-1", Scenarios: []string{"homepage", "search"},
		AnomalyRateLimit: 0.5,
		Metrics: []experiment.MetricSpec{
			{Name: "latency", Type: experiment.MetricLatency, Primary: true,
				Alpha: 0.05, Beta: 0.2, MDE: 10, SigmaSD: 25},
			{Name: "error", Type: experiment.MetricErrorRate,
				Alpha: 0.05, Beta: 0.2, MDE: 0.05},
		},
	}
}

func TestCreateRequiresVersions(t *testing.T) {
	engine, _ := newTestEngine(t, 0)
	spec := baseSpec("exp1")
	spec.ModelVersion = ""
	if _, err := engine.Create(spec); err == nil {
		t.Fatal("expected error for missing model version")
	}
}

func TestCreateComputesFixedSampleSize(t *testing.T) {
	engine, _ := newTestEngine(t, 0)
	st, err := engine.Create(baseSpec("exp2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range st.Spec.Metrics {
		if m.RequiredPerGroup <= 0 {
			t.Fatalf("metric %s has no required sample size", m.Name)
		}
	}
}

func TestBucketingIsDeterministicAndStable(t *testing.T) {
	g1 := experiment.AssignBucket(1, "exp", "user-42")
	g2 := experiment.AssignBucket(1, "exp", "user-42")
	if g1 != g2 {
		t.Fatal("bucket assignment is not deterministic")
	}
	// Different epoch salt may remap; same input across calls stays stable.
	if experiment.AssignBucket(1, "exp", "user-42") != g1 {
		t.Fatal("bucket changed across calls")
	}
}

func TestEvaluateRejectsEarlyVictory(t *testing.T) {
	engine, _ := newTestEngine(t, 0)
	st, err := engine.Create(baseSpec("exp3"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
			SubjectID: "sub", Caller: "svc-a", Scenario: "search",
		}); err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := engine.Evaluate(st.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.DeclaredWinner != "" || receipt.StopReason != "" {
		t.Fatalf("winner declared before fixed sample: %+v", receipt)
	}
	if receipt.Note == "" {
		t.Fatal("expected explanatory note for insufficient sample")
	}
	loaded, _ := engine.Get(st.Spec.ID)
	if loaded.Status != experiment.StatusRunning {
		t.Fatalf("experiment should stay running, got %s", loaded.Status)
	}
}

func TestRollbackRetiresBucketsAndBlocksReuse(t *testing.T) {
	engine, _ := newTestEngine(t, 0)
	st, err := engine.Create(baseSpec("exp4"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
		SubjectID: "legacy-user", Caller: "svc-a", Scenario: "homepage",
	}); err != nil {
		t.Fatal(err)
	}
	rb, err := engine.Rollback(st.Spec.ID, "validate retirement")
	if err != nil {
		t.Fatal(err)
	}
	if rb.Epoch != 2 || len(rb.Retired) != 1 {
		t.Fatalf("rollback state wrong: epoch=%d retired=%d", rb.Epoch, len(rb.Retired))
	}
	if _, err := rb.LookupAssignment("legacy-user"); !errors.Is(err, experiment.ErrRetiredBucket) {
		t.Fatalf("expected ErrRetiredBucket, got %v", err)
	}
	// A fresh subject in the new epoch can be assigned and looked up.
	if _, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
		SubjectID: "new-user", Caller: "svc-b", Scenario: "homepage",
	}); err != nil {
		t.Fatal(err)
	}
	loaded, _ := engine.Get(st.Spec.ID)
	g, err := loaded.LookupAssignment("new-user")
	if err != nil {
		t.Fatalf("new epoch lookup failed: %v", err)
	}
	if g != experiment.AssignBucket(2, st.Spec.ID, "new-user") {
		t.Fatal("new epoch bucket mismatch")
	}
}

func TestFailuresAreRetainedWithCallerAndStatus(t *testing.T) {
	engine, _ := newTestEngine(t, 1.0) // every mock call fails
	st, err := engine.Create(baseSpec("exp5"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
		SubjectID: "u1", Caller: "billing-svc", Scenario: "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Failure == nil || res.Failure.Caller != "billing-svc" {
		t.Fatalf("failure record missing caller: %+v", res.Failure)
	}
	failures, err := engine.Failures(st.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(failures) != 1 || failures[0].Stage != "mock_invoke" {
		t.Fatalf("unexpected failures: %+v", failures)
	}
}

func TestStopRecordsReasonAndBlocksIngest(t *testing.T) {
	engine, _ := newTestEngine(t, 0)
	st, err := engine.Create(baseSpec("exp6"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Stop(st.Spec.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
		SubjectID: "u", Caller: "c", Scenario: "search",
	}); !errors.Is(err, experiment.ErrExperimentStopped) {
		t.Fatalf("expected stopped error, got %v", err)
	}
	loaded, _ := engine.Get(st.Spec.ID)
	if len(loaded.StopHistory) != 1 || loaded.StopHistory[0].Reason != experiment.StopManual {
		t.Fatalf("stop history wrong: %+v", loaded.StopHistory)
	}
}
