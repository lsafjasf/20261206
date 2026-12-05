package guard_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/guard"
	"runtimeguard/internal/mock"
	"runtimeguard/internal/store"
)

func setupEngine(t *testing.T) (*guard.Engine, *mock.Provider, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	provider, err := mock.New(dir)
	if err != nil {
		t.Fatalf("mock.New: %v", err)
	}
	storage, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	engine, err := guard.NewEngine(provider, storage)
	if err != nil {
		t.Fatalf("guard.NewEngine: %v", err)
	}
	return engine, provider, storage, dir
}

func TestChangePausesWritesAndApprovalResumes(t *testing.T) {
	engine, provider, _, dir := setupEngine(t)
	plan, err := engine.CreatePlan("alice", "release", []domain.Step{
		{ID: "draft", Title: "draft", Action: "draft",
			RequiredCapabilities: []string{"model/assistant"}},
		{ID: "publish", Title: "publish", Action: "publish",
			RequiredCapabilities: []string{"model/assistant"}},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	first, err := engine.ExecuteStep(plan.ID, "draft", "alice")
	if err != nil {
		t.Fatalf("ExecuteStep draft: %v", err)
	}
	if first.CapabilityDigests["model/assistant"] == "" {
		t.Fatal("first result did not retain capability digest")
	}
	oldDigest := first.CapabilityDigests["model/assistant"]

	if _, err := provider.Update("ops", domain.Capability{
		ID: "model/assistant", Kind: domain.KindModel, Version: "gpt-5.2-mini",
	}); err != nil {
		t.Fatalf("update capability: %v", err)
	}
	report, err := engine.Scan()
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.NewChanges) != 1 || !report.Gate.Paused {
		t.Fatalf("scan report = %+v, want one unconfirmed change and paused gate", report)
	}
	if report.BatchID == "" {
		t.Fatal("scan did not allocate a batch")
	}

	if _, err := engine.ExecuteStep(plan.ID, "publish", "alice"); !errors.Is(err, guard.ErrWritePaused) {
		t.Fatalf("ExecuteStep while paused err = %v, want ErrWritePaused", err)
	}
	if _, err := engine.CreatePlan("alice", "blocked", []domain.Step{
		{ID: "x", RequiredCapabilities: []string{"tool/search"}},
	}); !errors.Is(err, guard.ErrWritePaused) {
		t.Fatalf("CreatePlan while paused err = %v, want ErrWritePaused", err)
	}

	queried, err := engine.Plan(plan.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if queried.Status != "needs_reconfirmation" || len(queried.ReconfirmationStepIDs()) != 2 {
		t.Fatalf("queried plan = %+v, want both steps flagged", queried)
	}
	if queried.Steps[0].Result == nil || queried.Steps[0].Result.CapabilityDigests["model/assistant"] != oldDigest {
		t.Fatal("completed step lost its old result")
	}

	scanBatch, err := engine.Batch(report.BatchID)
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if len(scanBatch.Changes) != 1 || scanBatch.Changes[0].Kind != domain.ChangeModified {
		t.Fatalf("scan batch changes = %+v", scanBatch.Changes)
	}
	if len(scanBatch.OldResults) != 1 || scanBatch.OldResults[0].StepID != "draft" {
		t.Fatalf("scan batch old results = %+v", scanBatch.OldResults)
	}
	assertBatchFile(t, dir, scanBatch.ID, func(batch domain.Batch) bool {
		return len(batch.Changes) == 1 && len(batch.OldResults) == 1
	})

	changes := engine.Changes()
	if len(changes) != 1 {
		t.Fatalf("changes = %+v", changes)
	}
	change, approvalBatch, err := engine.ApproveChange(changes[0].ID, "reviewer", "accepted upgrade")
	if err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if !change.Confirmed || change.ConfirmedBy != "reviewer" {
		t.Fatalf("approved change = %+v", change)
	}
	if len(approvalBatch.Approvals) != 1 || approvalBatch.Trigger != "manual_approval" {
		t.Fatalf("approval batch = %+v", approvalBatch)
	}
	if gate := engine.Gate(); gate.Paused {
		t.Fatalf("gate still paused after approval: %+v", gate)
	}

	released, err := engine.Plan(plan.ID)
	if err != nil {
		t.Fatalf("Plan after approval: %v", err)
	}
	if released.Status != "active" || len(released.ReconfirmationStepIDs()) != 0 {
		t.Fatalf("plan after approval = %+v, want active with cleared flags", released)
	}
	second, err := engine.ExecuteStep(plan.ID, "publish", "alice")
	if err != nil {
		t.Fatalf("ExecuteStep after approval: %v", err)
	}
	if second.CapabilityDigests["model/assistant"] == oldDigest {
		t.Fatal("second result did not use the changed capability")
	}
	failures, err := engine.Failures("alice")
	if err != nil {
		t.Fatalf("Failures: %v", err)
	}
	if len(failures) == 0 {
		t.Fatal("paused attempts were not retained as failures")
	}
}

func TestRemovedCapabilityFlagsStepAndKeepsOldResult(t *testing.T) {
	engine, provider, _, _ := setupEngine(t)
	plan, err := engine.CreatePlan("bob", "search", []domain.Step{
		{ID: "lookup", Action: "lookup", RequiredCapabilities: []string{"tool/search"}},
		{ID: "next", Action: "next", RequiredCapabilities: []string{"tool/search"}},
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if _, err := engine.ExecuteStep(plan.ID, "lookup", "bob"); err != nil {
		t.Fatalf("ExecuteStep: %v", err)
	}
	if _, err := provider.Remove("ops", "tool/search"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := engine.Scan(); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	changes := engine.Changes()
	if len(changes) != 1 || changes[0].Kind != domain.ChangeRemoved {
		t.Fatalf("changes = %+v, want removed", changes)
	}
	queried, err := engine.Plan(plan.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(queried.ReconfirmationStepIDs()) != 2 {
		t.Fatalf("steps flagged = %+v", queried.ReconfirmationStepIDs())
	}
	if queried.Steps[0].Result == nil || queried.Steps[0].Status != domain.StepCompleted {
		t.Fatal("completed old result was not retained after removal")
	}
}

func TestAddedAndDelayedScenariosRetainMockCallers(t *testing.T) {
	engine, provider, _, _ := setupEngine(t)
	if _, err := provider.Add("ops", domain.Capability{
		ID: "material/catalog", Kind: domain.KindMaterial, Version: "v1",
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	until := time.Now().Add(time.Hour)
	if _, err := provider.Delay("ops", "model/assistant", until); err != nil {
		t.Fatalf("Delay: %v", err)
	}
	report, err := engine.Scan()
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.NewChanges) != 2 {
		t.Fatalf("new changes = %+v, want added and delayed", report.NewChanges)
	}
	kinds := map[domain.ChangeKind]bool{}
	for _, change := range engine.Changes() {
		kinds[change.Kind] = true
	}
	if !kinds[domain.ChangeAdded] || !kinds[domain.ChangeDelayed] {
		t.Fatalf("change kinds = %+v", kinds)
	}
	if !engine.Gate().Paused {
		t.Fatal("added/delayed changes did not close the write gate")
	}

	rec, err := provider.Invoke("worker", "model/assistant", "model.generate")
	if !errors.Is(err, mock.ErrCapabilityDelayed) || rec.Status != mock.CallPending {
		t.Fatalf("delayed invoke = %+v, %v", rec, err)
	}
	_, err = provider.Invoke("worker", "tool/missing", "tool.call")
	if !errors.Is(err, mock.ErrCapabilityNotFound) {
		t.Fatalf("missing invoke err = %v", err)
	}
	_, err = provider.Remove("worker", "tool/missing")
	if !errors.Is(err, mock.ErrCapabilityNotFound) {
		t.Fatalf("missing remove err = %v", err)
	}
	calls := provider.Calls("worker", "")
	if len(calls) != 3 {
		t.Fatalf("worker calls = %+v, want 3", calls)
	}
	failed := provider.Calls("worker", mock.CallFailed)
	if len(failed) != 2 {
		t.Fatalf("failed calls = %+v, want 2", failed)
	}
}

func TestBaselineAndApprovalSurviveRestart(t *testing.T) {
	engine, provider, _, dir := setupEngine(t)
	if _, err := provider.Update("ops", domain.Capability{
		ID: "material/handbook", Kind: domain.KindMaterial, Version: "2027.01",
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := engine.Scan(); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	changes := engine.Changes()
	if len(changes) != 1 {
		t.Fatalf("changes = %+v", changes)
	}
	if _, _, err := engine.ApproveChange(changes[0].ID, "reviewer", "ok"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}

	provider2, err := mock.New(dir)
	if err != nil {
		t.Fatalf("mock.New restart: %v", err)
	}
	storage2, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New restart: %v", err)
	}
	engine2, err := guard.NewEngine(provider2, storage2)
	if err != nil {
		t.Fatalf("NewEngine restart: %v", err)
	}
	if engine2.Gate().Paused {
		t.Fatal("approved change became unconfirmed after restart")
	}
	view := engine2.CapabilityView()
	if view.Baseline.Digest == "" || len(view.Changes) != 1 || !view.Changes[0].Confirmed {
		t.Fatalf("restart view = %+v", view)
	}
}

func assertBatchFile(t *testing.T, dir, id string, check func(domain.Batch) bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "batches", id+".json"))
	if err != nil {
		t.Fatalf("read batch file: %v", err)
	}
	var batch domain.Batch
	if err := json.Unmarshal(raw, &batch); err != nil {
		t.Fatalf("decode batch file: %v", err)
	}
	if !check(batch) {
		t.Fatalf("batch file check failed: %+v", batch)
	}
}
