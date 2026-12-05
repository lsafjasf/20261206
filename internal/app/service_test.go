package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBranchRetryKeepsBaselineAndSiblings(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store)
	actor := Actor{Name: "editor", Role: RoleEditor}
	answer := "本团队保证在 30 天内向 Acme 交付 2 个模块。"
	created, err := service.CreateRun(actor, CreateRunRequest{
		Answer:       answer,
		Variants:     []string{"formal", "natural"},
		ModelVersion: "mock-1.2",
		FailureDefinitions: []FailureDefinition{{
			Variant: "natural", Reason: "simulated provider outage",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != RunPartial {
		t.Fatalf("status = %q, want partial", created.Status)
	}
	baselineID := created.Baseline.ID
	failedBranch := created.Branches[1]
	retried, err := service.RetryBranch(actor, created.ID, failedBranch.ID, RetryRequest{
		IgnoreFailures: []string{created.Baseline.FailureDefinitions[0].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if retried.Baseline.ID != baselineID || retried.Baseline.Answer != answer {
		t.Fatal("retry mutated the immutable baseline")
	}
	if retried.Status != RunCompleted {
		t.Fatalf("status after retry = %q, want completed", retried.Status)
	}
	if len(retried.Branches[0].Attempts) != 1 {
		t.Fatal("retry re-ran an unaffected branch")
	}
	if len(retried.Branches[1].Attempts) != 2 {
		t.Fatal("failed branch did not receive a new attempt")
	}
	if len(retried.Snapshots) != 3 {
		t.Fatalf("snapshots = %d, want 3", len(retried.Snapshots))
	}
	if _, err := os.Stat(filepath.Join(store.DataDir(), "state.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.DataDir(), "archive.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRetryWithoutIgnoreStillFailsAndAddsSnapshot(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store)
	actor := Actor{Name: "editor", Role: RoleEditor}
	created, err := service.CreateRun(actor, CreateRunRequest{
		Answer:       "We will deliver 3 units on Friday.",
		Variants:     []string{"formal"},
		ModelVersion: "mock-1.1",
		FailureDefinitions: []FailureDefinition{{
			Match: "Friday", Reason: "timeout",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	retried, err := service.Retry(actor, created.ID, RetryRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(retried.Branches[0].Attempts) != 2 {
		t.Fatal("expected a second failed attempt")
	}
	if retried.Branches[0].Status != BranchFailed {
		t.Fatal("branch unexpectedly succeeded")
	}
}

func TestArchiveVisibility(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store)
	editor := Actor{Name: "editor", Role: RoleEditor}
	if _, err := service.CreateRun(editor, CreateRunRequest{Answer: "API ships on Friday."}); err != nil {
		t.Fatal(err)
	}
	viewer := Actor{Name: "viewer", Role: RoleViewer}
	if _, err := service.Archive(viewer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("viewer archive error = %v, want forbidden", err)
	}
	records, err := service.Archive(editor)
	if err != nil || len(records) != 1 {
		t.Fatalf("editor archive = %d records, err %v", len(records), err)
	}
	if records[0].ModelVersion == "" || len(records[0].InputVariants) == 0 {
		t.Fatal("archive omitted input variants or model version")
	}
}

func TestUnknownRoleFailsClosed(t *testing.T) {
	actor := NormalizeActor("operator", "superuser")
	if actor.Role != RoleViewer {
		t.Fatalf("unknown role = %q, want viewer", actor.Role)
	}
	if actor.Can(PermissionRunsWrite) {
		t.Fatal("unknown role retained write permission")
	}
}

func TestRetryUnknownBranchReturnsNotFound(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store)
	actor := Actor{Name: "editor", Role: RoleEditor}
	run, err := service.CreateRun(actor, CreateRunRequest{Answer: "We ship on Friday."})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Retry(actor, run.ID, RetryRequest{BranchIDs: []string{"br_missing"}})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown branch error = %v, want not found", err)
	}
}
