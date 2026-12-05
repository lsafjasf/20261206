package service_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/model"
	"deprecatedapi/internal/service"
	"deprecatedapi/internal/store"
)

func newTestService(t *testing.T) *service.Service {
	t.Helper()
	root := filepath.Join("..", "..", "mockdata")
	repositoryCatalog, err := catalog.Load(filepath.Join(root, "repositories.json"))
	if err != nil {
		t.Fatal(err)
	}
	loader, err := callsnapshot.Load(filepath.Join(root, "callers.json"), root)
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(repositoryCatalog, loader, store.New(t.TempDir()))
	if err := svc.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	return svc
}

func findGroup(t *testing.T, groups []model.Group, language string) model.Group {
	t.Helper()
	for _, group := range groups {
		if group.Language == language {
			return group
		}
	}
	t.Fatalf("group for language %q not found", language)
	return model.Group{}
}

func TestBootstrapGroupsByLanguageVersionAndBatch(t *testing.T) {
	svc := newTestService(t)
	groups := svc.Groups()
	if len(groups) != 5 {
		t.Fatalf("got %d groups, want 5", len(groups))
	}
	seen := map[string]bool{}
	for _, group := range groups {
		key := group.Language + "|" + group.PackageVersion + "|" + group.ReleaseBatch
		if seen[key] {
			t.Fatalf("duplicate grouping key %q", key)
		}
		seen[key] = true
		if group.MigrationStatus != model.StatusPending {
			t.Fatalf("new group %s status = %s", group.ID, group.MigrationStatus)
		}
	}
	state := svc.State()
	if len(state.CallSites) != 6 || len(state.Reminders) != 6 {
		t.Fatalf("got %d call sites and %d reminders, want 6 and 6", len(state.CallSites), len(state.Reminders))
	}
	relocated := state.CallSites["payments-service/payments-go-lookup"]
	if !relocated.DefinitionRelocated || relocated.ResolvedDefinition == nil {
		t.Fatalf("moved definition was not relocated: %+v", relocated)
	}
	if relocated.ResolvedDefinition.File != "lookup/legacy.go" || relocated.ResolvedDefinition.Line != 74 {
		t.Fatalf("resolved definition = %+v", relocated.ResolvedDefinition)
	}
	validations := svc.Loader().Validations()
	for _, validation := range validations {
		if !validation.Validated {
			t.Fatalf("snapshot %s was not validated", validation.SnapshotID)
		}
	}
}

func TestGroupConfirmationIsTransactional(t *testing.T) {
	svc := newTestService(t)
	goGroup := findGroup(t, svc.Groups(), "go")
	_, err := svc.ConfirmGroups(service.ConfirmationRequest{
		Actor: "alice",
		Note:  "reviewed",
		Updates: []service.StatusUpdate{
			{GroupID: goGroup.ID, Status: model.StatusConfirmed},
			{GroupID: "grp-missing", Status: model.StatusConfirmed},
		},
	})
	if err == nil {
		t.Fatal("expected transaction to fail")
	}
	group, ok := svc.Group(goGroup.ID)
	if !ok || group.MigrationStatus != model.StatusPending {
		t.Fatalf("failed transaction mutated group: %+v", group)
	}

	result, err := svc.ConfirmGroups(service.ConfirmationRequest{
		Actor: "alice",
		Note:  "manual review completed",
		Updates: []service.StatusUpdate{
			{GroupID: goGroup.ID, Status: model.StatusInProgress},
			{GroupID: findGroup(t, svc.Groups(), "python").ID, Status: model.StatusConfirmed},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 2 {
		t.Fatalf("got %d updated groups, want 2", len(result.Groups))
	}
}

func TestSnapshotRequiresConfirmedGroupAndValidatedCallSnapshot(t *testing.T) {
	svc := newTestService(t)
	goGroup := findGroup(t, svc.Groups(), "go")
	_, _, err := svc.CreateMigrationSnapshot(service.CreateSnapshotRequest{
		CallSnapshotID: "cs-payments-1.0.0",
		GroupIDs:       []string{goGroup.ID},
		ConfirmedBy:    "alice",
		Note:           "reviewed",
	})
	if err == nil {
		t.Fatal("expected unconfirmed group to be rejected")
	}
	if _, err := svc.ConfirmGroups(service.ConfirmationRequest{
		Actor: "alice",
		Note:  "manual review completed",
		Updates: []service.StatusUpdate{
			{GroupID: goGroup.ID, Status: model.StatusConfirmed},
		},
	}); err != nil {
		t.Fatal(err)
	}
	document, record, err := svc.CreateMigrationSnapshot(service.CreateSnapshotRequest{
		CallSnapshotID: "cs-payments-1.0.0",
		GroupIDs:       []string{goGroup.ID},
		ConfirmedBy:    "alice",
		Note:           "old call snapshot verified",
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.CallSnapshot.SHA256 == "" || document.CallSnapshot.SHA256 != record.CallSnapshotSHA256 {
		t.Fatalf("snapshot lacks validated call snapshot checksum: %+v", record)
	}
	if document.ContentSHA256 == "" {
		t.Fatal("snapshot content checksum is empty")
	}
	if _, err := os.Stat(record.File); err != nil {
		t.Fatalf("snapshot file missing: %v", err)
	}
	data, err := os.ReadFile(record.File)
	if err != nil {
		t.Fatal(err)
	}
	var persisted service.MigrationSnapshot
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.ContentSHA256 != record.ContentSHA256 {
		t.Fatal("persisted snapshot checksum differs from record")
	}
}

func TestUpgradeRevokesOnlyCorrespondingReminder(t *testing.T) {
	svc := newTestService(t)
	result, err := svc.UpgradeCaller("payments-service", service.UpgradeRequest{
		ToVersion: "1.1.0",
		Actor:     "release-bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.RevokedReminderIDs) != 1 {
		t.Fatalf("revoked %d reminders, want only the removed Go call", len(result.RevokedReminderIDs))
	}
	if len(result.RetainedReminderIDs) != 3 {
		t.Fatalf("retained %d payments reminders, want 3", len(result.RetainedReminderIDs))
	}
	if len(result.UnaffectedReminderIDs) != 2 {
		t.Fatalf("affected unrelated reminders: %v", result.UnaffectedReminderIDs)
	}
	state := svc.State()
	for _, id := range result.UnaffectedReminderIDs {
		if state.Reminders[id].State != model.ReminderActive {
			t.Fatalf("unrelated reminder %s was changed", id)
		}
	}
	for _, id := range result.RevokedReminderIDs {
		if state.Reminders[id].State != model.ReminderRevoked {
			t.Fatalf("target reminder %s was not revoked", id)
		}
		if state.Reminders[id].RevokedReason != "caller_upgraded" {
			t.Fatalf("target reminder %s has reason %q", id, state.Reminders[id].RevokedReason)
		}
	}
	if result.ActiveReminderCount != 5 {
		t.Fatalf("active reminders = %d, want 5", result.ActiveReminderCount)
	}
}

func TestOldDefinitionEntryRelocatesByStableSymbolID(t *testing.T) {
	svc := newTestService(t)
	moves, err := svc.Relocate(service.RelocateRequest{
		FromRepoVersion: "go-sdk-v1.4.0",
		ToRepoVersion:   "go-sdk-v1.5.0",
		FromDefinition: &model.Definition{
			File:   "legacy/lookup.go",
			Line:   31,
			Column: 6,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 || moves[0].Status != "relocated" {
		t.Fatalf("unexpected relocation result: %+v", moves)
	}
	if moves[0].SymbolID != "go-legacy-lookup" {
		t.Fatalf("resolved symbol = %q", moves[0].SymbolID)
	}
	if moves[0].ToDefinition == nil || moves[0].ToDefinition.File != "lookup/legacy.go" ||
		moves[0].ToDefinition.Line != 74 {
		t.Fatalf("old definition was not relocated: %+v", moves[0].ToDefinition)
	}
}
