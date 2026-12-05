package engine_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"regionpolicy/internal/archive"
	"regionpolicy/internal/domain"
	"regionpolicy/internal/engine"
	"regionpolicy/internal/mock"
)

func fixedClock() func() time.Time {
	fixed := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	return func() time.Time { return fixed }
}

func newTestService(t *testing.T) (*engine.Engine, *archive.Store, *domain.Policy) {
	t.Helper()
	policy, err := mock.LoadPolicy(filepath.Join("..", "..", "mockdata", "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := archive.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := engine.New(policy, store, engine.WithClock(fixedClock()))
	if err := service.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	return service, store, policy
}

func TestRegionalRetrievalComparisonAndSupersessionLifecycle(t *testing.T) {
	service, store, _ := newTestService(t)
	const policyID = "housing-fund-base"

	scopes, err := service.Scopes(policyID, "2026-12-06", "")
	if err != nil || len(scopes) != 10 {
		t.Fatalf("Scopes() len=%d err=%v", len(scopes), err)
	}

	gz, err := service.Query(engine.QueryRequest{
		PolicyID: policyID, Date: "2026-12-06", Regions: []string{"CN-GZ"},
		Question: "广州 缴存基数 下限 上限 比例",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gz.MatchedVersionIDs) != 2 {
		t.Fatalf("Guangzhou matched versions = %v, want A and B", gz.MatchedVersionIDs)
	}
	for _, value := range []string{"2300", "2500", "36288", "38920"} {
		if !contains(gz.Answer, value) {
			t.Fatalf("Guangzhou answer missing both versions value %s: %s", value, gz.Answer)
		}
	}
	if !hasWarning(gz.Warnings, "CF-housing-fund-base-MISMATCH-base.lower__gz-hpf-2026-a__gz-hpf-2026-b") {
		t.Fatalf("Guangzhou conflict warning missing: %+v", gz.Warnings)
	}

	sh, err := service.Query(engine.QueryRequest{
		PolicyID: policyID, Date: "2026-12-06", Regions: []string{"CN-SH"},
		Question: "上海 2026 缴存基数 下限 上限 比例",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sh.MatchedVersionIDs[0] != "sh-hpf-2026" {
		t.Fatalf("SH matched = %v", sh.MatchedVersionIDs)
	}
	for _, value := range []string{"2890", "40120", "7%"} {
		if !contains(sh.Answer, value) {
			t.Fatalf("SH answer missing %s: %s", value, sh.Answer)
		}
	}
	for _, evidence := range sh.Evidence {
		if evidence.ProcessingStatus == domain.StatusRetracted {
			t.Fatal("retracted clause must not be evidence")
		}
	}

	sz, err := service.Query(engine.QueryRequest{
		PolicyID: policyID, Date: "2026-12-06", Regions: []string{"CN-SZ"},
		Question: "深圳 缴存基数 下限 上限 比例",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sz.MatchedVersionIDs[0] != "sz-hpf-2025" {
		t.Fatalf("SZ matched = %v", sz.MatchedVersionIDs)
	}
	if !hasWarning(sz.Warnings, "sz-2025-art5") {
		t.Fatalf("pending review warning missing: %+v", sz.Warnings)
	}

	comparison, err := service.Compare(engine.QueryRequest{
		PolicyID: policyID, Date: "2026-12-06", Regions: []string{"CN-SH", "CN-SZ"},
		Question: "上海深圳 缴存基数 比例",
	})
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Comparison.Comparable || !comparison.Comparison.CrossRegion {
		t.Fatalf("comparison flags = %+v", comparison.Comparison)
	}

	historical, err := service.Query(engine.QueryRequest{
		PolicyID: policyID, Date: "2024-08-01", Regions: []string{"CN-SH"},
		Question: "上海 2024 缴存基数 下限 上限",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(historical.MatchedVersionIDs) != 1 || historical.MatchedVersionIDs[0] != "sh-hpf-2024" {
		t.Fatalf("historical matched = %v", historical.MatchedVersionIDs)
	}
	if !hasWarning(historical.Warnings, "sh-hpf-2025") {
		t.Fatalf("historical warning missing: %+v", historical.Warnings)
	}

	newVersionBytes, err := os.ReadFile(filepath.Join("..", "..", "mockdata", "sz-hpf-2026-adjust.json"))
	if err != nil {
		t.Fatal(err)
	}
	var newVersion domain.Version
	if err := json.Unmarshal(newVersionBytes, &newVersion); err != nil {
		t.Fatal(err)
	}
	added, err := service.AddVersion(policyID, newVersion)
	if err != nil {
		t.Fatal(err)
	}
	if added.SupersededVersionID != "sz-hpf-2025" {
		t.Fatalf("superseded = %q", added.SupersededVersionID)
	}
	wantInvalidated := map[string]bool{sz.ID: true, comparison.ID: true}
	if len(added.InvalidatedSnapshotIDs) != 2 {
		t.Fatalf("invalidated = %v", added.InvalidatedSnapshotIDs)
	}
	for _, id := range added.InvalidatedSnapshotIDs {
		if !wantInvalidated[id] {
			t.Fatalf("unexpected invalidated snapshot %s", id)
		}
	}

	oldSnapshot, err := service.GetSnapshot(sz.ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldSnapshot.Validity != domain.ValidityInvalidated || oldSnapshot.Recheck == nil {
		t.Fatalf("old snapshot validity=%s recheck=%+v", oldSnapshot.Validity, oldSnapshot.Recheck)
	}
	invalidations, err := store.ListInvalidations()
	if err != nil || len(invalidations) != 2 {
		t.Fatalf("invalidations=%+v err=%v", invalidations, err)
	}

	overlapID := "CF-housing-fund-base-OVERLAP-gz-hpf-2026-a__gz-hpf-2026-b"
	resolved, err := service.ResolveConflict(overlapID, "测试处理：以 B 版为准")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != domain.ConflictResolved || resolved.ResolvedAt == nil {
		t.Fatalf("resolved conflict = %+v", resolved)
	}

	newSZ, err := service.Query(engine.QueryRequest{
		PolicyID: policyID, Date: "2026-12-06", Regions: []string{"CN-SZ"},
		Question: "深圳 补充通知 基数 比例",
	})
	if err != nil {
		t.Fatal(err)
	}
	if newSZ.MatchedVersionIDs[0] != "sz-hpf-2026-adjust" {
		t.Fatalf("new SZ matched = %v", newSZ.MatchedVersionIDs)
	}
	if !contains(newSZ.Answer, "41200") || !contains(newSZ.Answer, "2680") {
		t.Fatalf("new SZ answer missing values: %s", newSZ.Answer)
	}

	savedPolicy, exists, err := store.LoadPolicyState()
	if err != nil || !exists {
		t.Fatalf("policy state exists=%v err=%v", exists, err)
	}
	restarted := engine.New(savedPolicy, store, engine.WithClock(fixedClock()))
	if err := restarted.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	persistedConflict, err := restarted.GetConflict(overlapID)
	if err != nil || persistedConflict.Status != domain.ConflictResolved {
		t.Fatalf("restart conflict=%+v err=%v", persistedConflict, err)
	}
	persistedScopes, err := restarted.Scopes(policyID, "2026-12-06", "CN-SZ")
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range persistedScopes {
		if scope.VersionID == "sz-hpf-2025" && scope.Applicable {
			t.Fatal("old SZ version must remain superseded after restart")
		}
	}
}

func TestValidationErrors(t *testing.T) {
	service, _, _ := newTestService(t)
	if _, err := service.Scopes("missing", "2026-12-06", ""); err == nil {
		t.Fatal("expected not found for missing policy")
	}
	if _, err := service.Compare(engine.QueryRequest{Date: "2026-12-06", Regions: []string{"CN-SH"}}); err == nil {
		t.Fatal("expected cross-region validation error")
	}
	if _, err := service.ResolveConflict("missing", "x"); err == nil {
		t.Fatal("expected conflict not found")
	}
	if _, err := service.ResolveConflict("CF-housing-fund-base-OVERLAP-gz-hpf-2026-a__gz-hpf-2026-b", "  "); err == nil {
		t.Fatal("expected empty resolution validation error")
	}
}

func contains(value, wanted string) bool {
	return len(value) >= len(wanted) && indexString(value, wanted) >= 0
}

func hasWarning(warnings []string, wanted string) bool {
	for _, warning := range warnings {
		if contains(warning, wanted) {
			return true
		}
	}
	return false
}

func indexString(value, target string) int {
	for i := 0; i+len(target) <= len(value); i++ {
		if value[i:i+len(target)] == target {
			return i
		}
	}
	return -1
}
