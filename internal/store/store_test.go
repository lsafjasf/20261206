package store

import (
	"os"
	"testing"
	"time"

	"toolplan/internal/domain"
)

func TestStoreReloadsPlanAuditAndFailures(t *testing.T) {
	root := t.TempDir()
	st, err := Open(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	now := time.Now().UTC()
	plan := &domain.Plan{
		ID:        "plan-reload",
		State:     domain.PlanPendingConfirmation,
		CreatedAt: now,
		UpdatedAt: now,
		Candidates: []domain.Candidate{{
			ToolID: "docs.search", ToolVersion: "1.4.2", Eligible: true, Selected: true,
		}},
		Decision: domain.Decision{
			SelectedToolID: "docs.search", SelectedToolVersion: "1.4.2",
			Rationale: "read-only candidate selected",
		},
	}
	if err := st.SavePlan(plan); err != nil {
		t.Fatalf("save plan: %v", err)
	}
	if plan.ReplaySHA256 == "" {
		t.Fatal("replay hash was not generated")
	}
	info, err := os.Stat(plan.PlanFile)
	if err != nil {
		t.Fatalf("stat plan file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("plan permissions = %o, want 600", info.Mode().Perm())
	}

	audit := domain.AuditRecord{
		ID: "audit-1", At: now, Type: "plan_created", Actor: "alice", PlanID: plan.ID,
		ToolID: plan.Decision.SelectedToolID, ToolVersion: plan.Decision.SelectedToolVersion,
		Rationale: plan.Decision.Rationale,
	}
	if err := st.AppendAudit(audit); err != nil {
		t.Fatalf("append audit: %v", err)
	}
	failure := domain.FailureRecord{
		ID: "failure-1", PlanID: plan.ID, CreatedAt: now, Code: "mock_capability_degraded",
		ToolID: "docs.search", ExpectedVersion: "1.4.2", AutomaticFallback: false,
		StateAfter: domain.PlanPendingConfirmation,
	}
	if err := st.AppendFailure(failure); err != nil {
		t.Fatalf("append failure: %v", err)
	}

	reopened, err := Open(root)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	loaded, err := reopened.LoadPlan(plan.ID)
	if err != nil {
		t.Fatalf("load plan: %v", err)
	}
	if loaded.ReplaySHA256 != plan.ReplaySHA256 || loaded.Decision.Rationale != plan.Decision.Rationale {
		t.Fatalf("loaded plan mismatch: %+v", loaded)
	}
	if got := reopened.Audit(); len(got) != 1 || got[0].Rationale == "" {
		t.Fatalf("loaded audit = %+v", got)
	}
	if got := reopened.Failures(); len(got) != 1 || got[0].AutomaticFallback {
		t.Fatalf("loaded failures = %+v", got)
	}
}
