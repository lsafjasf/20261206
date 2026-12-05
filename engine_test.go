package vswitch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	reg, err := NewRegistry([]Version{
		{Name: "v1", Capabilities: []string{"stream"}},
		{Name: "v2", Capabilities: []string{"stream", "tools", "json-mode"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return NewEngine(reg, store), dir
}

func planSteps() []Step {
	return []Step{
		{ID: "s1", Action: "fetch", Requires: []string{"stream"}, Config: map[string]string{"url": "/a"}},
		{ID: "s2", Action: "call-tool", Requires: []string{"tools"}, Config: map[string]string{"tool": "search"}},
		{ID: "s3", Action: "emit-json", Requires: []string{"json-mode"}},
	}
}

func TestNewBatchSnapshotsEveryStep(t *testing.T) {
	e, _ := testEngine(t)
	b, err := e.NewBatch("tester", "v2", planSteps())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Snapshots) != 3 {
		t.Fatalf("want 3 snapshots, got %d", len(b.Snapshots))
	}
	for _, s := range b.Snapshots {
		if s.Hash == "" || s.Version != "v2" {
			t.Fatalf("snapshot %+v missing hash/version", s)
		}
	}
	if b.Snapshots[0].Config["url"] != "/a" {
		t.Fatalf("snapshot lost original config: %+v", b.Snapshots[0].Config)
	}
}

func TestPlanTimeDisabledReceipt(t *testing.T) {
	e, _ := testEngine(t)
	b, err := e.NewBatch("tester", "v1", planSteps())
	if err != nil {
		t.Fatal(err)
	}
	if b.Steps[1].Status != StepDisabled || b.Steps[2].Status != StepDisabled {
		t.Fatalf("steps should be disabled under v1: %+v", b.Steps)
	}
	var disabled int
	for _, r := range b.Receipts {
		if r.Status == string(StepDisabled) && len(r.DisabledActions) > 0 {
			disabled++
		}
	}
	if disabled != 2 {
		t.Fatalf("want 2 disabled receipts, got %d", disabled)
	}
}

func TestDowngradeSwitchDisablesAndPersists(t *testing.T) {
	e, dir := testEngine(t)
	b, err := e.NewBatch("tester", "v2", planSteps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunNext(b.ID); err != nil {
		t.Fatal(err)
	}
	b, err = e.SwitchVersion(b.ID, "v1", "v2 quota exhausted")
	if err != nil {
		t.Fatal(err)
	}
	if b.ActualVersion != "v1" || b.RequestedVersion != "v1" {
		t.Fatalf("version fields wrong: %+v", b)
	}
	if b.Steps[1].Status != StepDisabled || b.Steps[2].Status != StepDisabled {
		t.Fatalf("downgrade should disable s2/s3: %+v", b.Steps)
	}
	if len(b.DowngradeReasons) == 0 {
		t.Fatal("downgrade reasons not recorded")
	}
	if len(b.Unfinished) != 0 {
		t.Fatalf("no steps should remain unfinished, got %v", b.Unfinished)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "batches", b.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk map[string]any
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk["actual_version"] != "v1" {
		t.Fatalf("batch JSON actual_version = %v", onDisk["actual_version"])
	}
	if reasons, ok := onDisk["downgrade_reasons"].([]any); !ok || len(reasons) == 0 {
		t.Fatalf("batch JSON missing downgrade_reasons: %v", onDisk["downgrade_reasons"])
	}
	if _, ok := onDisk["unfinished_steps"]; !ok {
		t.Fatal("batch JSON missing unfinished_steps")
	}
	var foundDisabledReceipt bool
	for _, r := range b.Receipts {
		if r.Status == string(StepDisabled) && strings.Contains(r.Reason, "cross-version disabled") {
			foundDisabledReceipt = true
		}
	}
	if !foundDisabledReceipt {
		t.Fatal("no receipt marks a cross-version disabled action")
	}
}

func TestCriticalIncompatibleRollsBackToCheckpoint(t *testing.T) {
	e, _ := testEngine(t)
	steps := []Step{
		{ID: "s1", Action: "fetch", Requires: []string{"stream"}},
		{ID: "s2", Action: "call-tool", Requires: []string{"tools"}, Critical: true},
	}
	b, err := e.NewBatch("tester", "v2", steps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunNext(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SwitchVersion(b.ID, "v1", "forced downgrade"); err != nil {
		t.Fatal(err)
	}
	_, err = e.RunNext(b.ID)
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("want ErrRolledBack, got %v", err)
	}
	b, err = e.store.LoadBatch(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.Steps[0].Status != StepDone || b.Steps[1].Status != StepPending {
		t.Fatalf("checkpoint state not restored: %+v", b.Steps)
	}
	if len(b.Unfinished) != 1 || b.Unfinished[0] != "s2" {
		t.Fatalf("unfinished steps wrong: %v", b.Unfinished)
	}
	last := b.Receipts[len(b.Receipts)-1]
	if last.Status != "rolled_back" || last.Action != "rollback" {
		t.Fatalf("rollback receipt missing: %+v", last)
	}
}

func TestUpgradeDoesNotAssumeNewCapabilitiesForOldPlan(t *testing.T) {
	e, _ := testEngine(t)
	b, err := e.NewBatch("tester", "v1", planSteps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SwitchVersion(b.ID, "v2", "upgrade available"); err != nil {
		t.Fatal(err)
	}
	b, err = e.store.LoadBatch(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Plan-time disabled steps stay disabled after the upgrade: the new
	// version's capabilities must not be retrofitted onto the old plan.
	if b.Steps[1].Status != StepDisabled || b.Steps[2].Status != StepDisabled {
		t.Fatalf("upgrade re-enabled plan-time disabled steps: %+v", b.Steps)
	}
	for i, s := range b.Steps {
		if s.PlannedWith != "v1" {
			t.Fatalf("step %d PlannedWith rewritten to %q", i, s.PlannedWith)
		}
	}
	if _, err := e.RunAll(b.ID); err != nil {
		t.Fatal(err)
	}
	b, _ = e.store.LoadBatch(b.ID)
	if b.Steps[0].Status != StepDone || b.Steps[1].Status != StepDisabled {
		t.Fatalf("unexpected final state: %+v", b.Steps)
	}
}

func TestConfigDivergenceFromSnapshotRejected(t *testing.T) {
	e, _ := testEngine(t)
	b, err := e.NewBatch("tester", "v2", planSteps())
	if err != nil {
		t.Fatal(err)
	}
	// Tamper with the persisted plan as if a new tool rewrote step config.
	b.Steps[0].Config["url"] = "/rewritten-by-new-tool"
	if err := e.store.SaveBatch(b); err != nil {
		t.Fatal(err)
	}
	_, err = e.RunNext(b.ID)
	if err == nil || !strings.Contains(err.Error(), "diverged from snapshot") {
		t.Fatalf("want snapshot divergence error, got %v", err)
	}
}
