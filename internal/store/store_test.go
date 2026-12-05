package store

import (
	"errors"
	"os"
	"testing"
	"time"

	"retrievalplan/internal/domain"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st := New(t.TempDir())
	if err := st.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return st
}

func TestPlanAndVersionRoundTrip(t *testing.T) {
	st := newTestStore(t)
	now := time.Now().UTC()
	meta := domain.PlanMeta{ID: "plan-1", Name: "one", CreatedAt: now, UpdatedAt: now, LatestVersion: 1}
	if err := st.WritePlan(meta); err != nil {
		t.Fatalf("WritePlan: %v", err)
	}
	read, err := st.ReadPlan("plan-1")
	if err != nil {
		t.Fatalf("ReadPlan: %v", err)
	}
	if read.Name != "one" || read.LatestVersion != 1 {
		t.Fatalf("unexpected plan: %#v", read)
	}
	version := domain.Version{
		PlanID: "plan-1", Version: 1, FilterHash: "hash", CreatedAt: now,
		Filters: []domain.Condition{{ID: "tenant", Field: "tenant", Operator: domain.OpEquals, Values: []string{"acme"}}},
	}
	if err := st.WriteVersion(version); err != nil {
		t.Fatalf("WriteVersion: %v", err)
	}
	versions, err := st.ListVersions("plan-1")
	if err != nil || len(versions) != 1 || versions[0].Version != 1 {
		t.Fatalf("ListVersions = %#v, %v", versions, err)
	}
}

func TestCacheRoundTripAndBindingFields(t *testing.T) {
	st := newTestStore(t)
	now := time.Now().UTC()
	env := domain.CacheEnvelope{
		PlanID: "plan-1", PlanVersion: 2, FilterHash: "hash", DatasetVersion: "mock",
		RequestKey: "abc123", Limit: 10, CreatedAt: now,
		Recall: domain.RecallResult{TotalMatched: 3},
	}
	if err := st.WriteCache(env); err != nil {
		t.Fatalf("WriteCache: %v", err)
	}
	read, err := st.ReadCache("plan-1", 2, "abc123")
	if err != nil {
		t.Fatalf("ReadCache: %v", err)
	}
	if read.PlanVersion != 2 || read.FilterHash != "hash" || read.Recall.TotalMatched != 3 {
		t.Fatalf("unexpected cache: %#v", read)
	}
	list, err := st.ListCaches("plan-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListCaches = %#v, %v", list, err)
	}
}

func TestFailureLogIsAppendOnlyAndBounded(t *testing.T) {
	st := newTestStore(t)
	for index := 0; index < 3; index++ {
		if err := st.AppendFailures(domain.FailureLog{
			PlanID: "plan-1", Version: index + 1, Source: "execution",
			CapturedAt: time.Now().UTC(),
			Failures:   []domain.RecordFailure{{RecordID: "r", Reason: "bad"}},
		}); err != nil {
			t.Fatalf("AppendFailures: %v", err)
		}
	}
	entries, err := st.ListFailures(2)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ListFailures = %#v, %v", entries, err)
	}
	if entries[1].Version != 3 {
		t.Fatalf("expected newest failure last, got %#v", entries)
	}
}

func TestRejectsUnsafePaths(t *testing.T) {
	st := newTestStore(t)
	if err := ValidatePlanID("../escape"); err == nil {
		t.Fatal("path traversal plan id was accepted")
	}
	if _, err := st.CachePath("plan-1", 1, "../key"); err == nil {
		t.Fatal("unsafe cache key was accepted")
	}
}

func TestJSONFilesAreOwnerOnly(t *testing.T) {
	st := newTestStore(t)
	if err := st.WritePlan(domain.PlanMeta{ID: "plan-1", Name: "one"}); err != nil {
		t.Fatal(err)
	}
	path, err := st.PlanPath("plan-1")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 file permissions, got %o", info.Mode().Perm())
	}
}

func TestReadMissingReturnsNotFound(t *testing.T) {
	st := newTestStore(t)
	_, err := st.ReadPlan("missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
