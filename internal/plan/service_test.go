package plan

import (
	"context"
	"errors"
	"testing"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/mock"
	"retrievalplan/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	st := store.New(t.TempDir())
	if err := st.Init(); err != nil {
		t.Fatalf("store init: %v", err)
	}
	return New(st, mock.New(2500)), st
}

func initialFilters() []domain.Condition {
	return []domain.Condition{
		{ID: "tenant", Field: "tenant", Operator: "eq", Values: []string{"acme"}},
		{ID: "status", Field: "status", Operator: "eq", Values: []string{"open"}},
		{ID: "window", Field: "created_at", Operator: "between", Values: []string{"2025-01-01", "2025-12-31"}},
	}
}

func createCasePlan(t *testing.T, service *Service) CreatePlanResult {
	t.Helper()
	result, err := service.CreatePlan(context.Background(), CreatePlanRequest{
		ID: "case-review", Name: "Case review", Domain: "investigations",
		CreatedBy: "alice", Filters: initialFilters(),
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if result.Version.Version != 1 || !result.Version.Executable {
		t.Fatalf("unexpected initial version: %#v", result.Version)
	}
	if result.Version.Estimate.EstimatedRecall <= 0 {
		t.Fatal("expected a non-zero estimate")
	}
	return result
}

func TestVersionedPlanWorkflow(t *testing.T) {
	service, st := newTestService(t)
	created := createCasePlan(t, service)

	first, err := service.Execute(context.Background(), "case-review", 1, ExecuteRequest{Limit: 1000})
	if err != nil {
		t.Fatalf("first execute: %v", err)
	}
	if first.CacheHit {
		t.Fatal("first execution should miss the cache")
	}
	if first.Recall.TotalMatched != created.Version.Estimate.EstimatedRecall {
		t.Fatalf("actual recall %d != estimate %d", first.Recall.TotalMatched, created.Version.Estimate.EstimatedRecall)
	}
	second, err := service.Execute(context.Background(), "case-review", 1, ExecuteRequest{Limit: 1000})
	if err != nil {
		t.Fatalf("second execute: %v", err)
	}
	if !second.CacheHit {
		t.Fatal("second execution should hit the version-bound cache")
	}

	candidates, err := service.GenerateCandidates(context.Background(), "case-review", CandidateRequest{
		BaseVersion: 1, CreatedBy: "alice", Goal: "increase coverage",
		ProposedFilters: []domain.Condition{
			{ID: "status", Field: "status", Operator: "eq", Values: []string{"open"}},
			{ID: "recent", Field: "created_at", Operator: "gte", Values: []string{"2025-06-01"}},
		},
	})
	if err != nil {
		t.Fatalf("GenerateCandidates: %v", err)
	}
	if len(candidates.Candidates) != 2 {
		t.Fatalf("expected two candidates, got %d", len(candidates.Candidates))
	}
	broad := candidates.Candidates[0]
	if broad.Executable {
		t.Fatal("candidate with removed filters should require confirmation")
	}
	if len(broad.BroadConditions) < 2 {
		t.Fatalf("expected broad conditions on candidate, got %#v", broad.BroadConditions)
	}

	var gate *GateError
	if _, err := service.Execute(context.Background(), "case-review", broad.Version, ExecuteRequest{Limit: 1000}); !errors.As(err, &gate) {
		t.Fatalf("expected GateError, got %v", err)
	} else if len(gate.Missing) == 0 {
		t.Fatal("gate should include the missing broad conditions")
	}

	confirmed, err := service.Confirm(context.Background(), "case-review", broad.Version, ConfirmRequest{
		Actor: "alice", Note: "scope reviewed",
	})
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !confirmed.Executable || len(confirmed.MissingConfirmations) != 0 {
		t.Fatalf("version should be executable after confirmation: %#v", confirmed)
	}
	execution, err := service.Execute(context.Background(), "case-review", broad.Version, ExecuteRequest{Limit: 1000})
	if err != nil {
		t.Fatalf("execute confirmed candidate: %v", err)
	}
	if execution.DiffScope == nil || execution.DiffScope.AddedCount == 0 {
		t.Fatalf("expected a non-empty diff scope, got %#v", execution.DiffScope)
	}
	if execution.Recall.TotalMatched <= first.Recall.TotalMatched {
		t.Fatalf("expected broad candidate recall %d to exceed %d", execution.Recall.TotalMatched, first.Recall.TotalMatched)
	}

	comparison, err := service.Compare("case-review", 1, broad.Version)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if !comparison.Broadening || comparison.EstimateDelta.RecallDelta <= 0 {
		t.Fatalf("comparison should report broadening: %#v", comparison)
	}
	if len(comparison.EstimateDelta.AddedScopes) == 0 {
		t.Fatal("dropping the tenant filter should add tenant:any permission impact")
	}

	if _, err := service.Select(context.Background(), "case-review", broad.Version, SelectRequest{
		Actor: "alice", Rationale: "acceptable cost after permission review",
		ComparedVersions:   []int{1},
		ExperimentSnapshot: &domain.ExperimentSnapshot{Notes: "offline replay"},
	}); err != nil {
		t.Fatalf("Select: %v", err)
	}
	path, err := st.VersionPath("case-review", broad.Version)
	if err != nil {
		t.Fatal(err)
	}
	var persisted domain.Version
	if err := st.ReadJSON(path, &persisted); err != nil {
		t.Fatalf("read persisted version: %v", err)
	}
	if len(persisted.Selections) != 1 || persisted.Selections[0].Rationale != "acceptable cost after permission review" {
		t.Fatalf("selection rationale was not persisted: %#v", persisted.Selections)
	}
	if len(persisted.Experiments) != 1 || persisted.Experiments[0].DatasetVersion == "" {
		t.Fatalf("experiment snapshot was not persisted: %#v", persisted.Experiments)
	}

	rollback, err := service.Rollback(context.Background(), "case-review", RollbackRequest{
		TargetVersion: 1, Actor: "alice", Rationale: "permission review failed",
	})
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if rollback.RollbackPoint == nil || rollback.RollbackPoint.TargetVersion != 1 {
		t.Fatalf("rollback point was not persisted: %#v", rollback.RollbackPoint)
	}
	if len(rollback.Selections) == 0 || rollback.Selections[0].Rationale == "" {
		t.Fatal("rollback rationale should be recorded on the new version")
	}
}

func TestCacheIsBoundToVersion(t *testing.T) {
	service, st := newTestService(t)
	createCasePlan(t, service)
	if _, err := service.Execute(context.Background(), "case-review", 1, ExecuteRequest{Limit: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GenerateCandidates(context.Background(), "case-review", CandidateRequest{
		BaseVersion: 1, CreatedBy: "alice", ProposedFilters: initialFilters(),
	}); err != nil {
		t.Fatal(err)
	}
	versionTwo := 2
	miss, err := service.Execute(context.Background(), "case-review", versionTwo, ExecuteRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if miss.CacheHit {
		t.Fatal("identical filters must still use a version-specific cache entry")
	}
	hit, err := service.Execute(context.Background(), "case-review", versionTwo, ExecuteRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !hit.CacheHit {
		t.Fatal("second execution of v2 should hit its own cache")
	}

	caches, err := service.Caches("case-review")
	if err != nil {
		t.Fatal(err)
	}
	var v2Key string
	for _, entry := range caches {
		if entry.PlanVersion == versionTwo {
			v2Key = entry.RequestKey
		}
	}
	if v2Key == "" {
		t.Fatal("v2 cache entry not found")
	}
	env, err := st.ReadCache("case-review", versionTwo, v2Key)
	if err != nil {
		t.Fatal(err)
	}
	env.FilterHash = "tampered-filter-hash"
	if err := st.WriteCache(env); err != nil {
		t.Fatal(err)
	}
	afterTamper, err := service.Execute(context.Background(), "case-review", versionTwo, ExecuteRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if afterTamper.CacheHit {
		t.Fatal("cache entry with a mismatched filter hash must be ignored")
	}
}

func TestMockFailuresArePersisted(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreatePlan(context.Background(), CreatePlanRequest{
		ID: "failure-check", Name: "Failure check", CreatedBy: "alice",
		Filters: []domain.Condition{
			{ID: "amount", Field: "amount", Operator: "gte", Values: []string{"0"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	execution, err := service.Execute(context.Background(), "failure-check", 1, ExecuteRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(execution.Recall.Failures) == 0 {
		t.Fatal("expected malformed mock records to be reported")
	}
	logs, err := service.Failures(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 || len(logs[len(logs)-1].Failures) == 0 {
		t.Fatalf("execution failures were not persisted: %#v", logs)
	}
}
