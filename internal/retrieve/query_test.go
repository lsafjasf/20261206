package retrieve_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"regionpolicy/internal/domain"
	"regionpolicy/internal/mock"
	"regionpolicy/internal/retrieve"
)

func mustLoadPolicy(t *testing.T) *domain.Policy {
	t.Helper()
	policy, err := mock.LoadPolicy(filepath.Join("..", "..", "mockdata", "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestResolveScopesCurrentDate(t *testing.T) {
	policy := mustLoadPolicy(t)
	views, err := retrieve.ResolveScopes(policy, "2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]domain.ScopeView, len(views))
	for _, view := range views {
		byID[view.VersionID] = view
	}
	if !byID["sh-hpf-2026"].Applicable || byID["sh-hpf-2026"].State != domain.ScopeCurrent {
		t.Fatalf("SH 2026 scope = %+v", byID["sh-hpf-2026"])
	}
	if byID["sh-hpf-2024"].Applicable || byID["sh-hpf-2024"].State != domain.ScopeExpired {
		t.Fatalf("SH 2024 scope = %+v", byID["sh-hpf-2024"])
	}
	if !byID["gz-hpf-2026-a"].Applicable || !byID["gz-hpf-2026-b"].Applicable {
		t.Fatal("Guangzhou unlinked overlapping versions must both remain applicable")
	}
}

func TestHistoricalDateOnlySelectsThatPeriod(t *testing.T) {
	policy := mustLoadPolicy(t)
	views, err := retrieve.ResolveScopes(policy, "2024-08-01")
	if err != nil {
		t.Fatal(err)
	}
	applicable := retrieve.ApplicableViews(views, "CN-SH")
	if len(applicable) != 1 || applicable[0].VersionID != "sh-hpf-2024" {
		t.Fatalf("historical SH applicable = %+v", applicable)
	}
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.FixedZone("CST", 8*3600))
	request := retrieve.Request{Date: "2024-08-01", Region: "CN-SH", Question: "上海 2024 缴存基数 下限 上限 比例"}
	panel, _, warnings, err := retrieve.BuildPanel(policy, views, request, "CN-SH", now)
	if err != nil {
		t.Fatal(err)
	}
	if panel.Scope == nil || panel.Scope.VersionID != "sh-hpf-2024" {
		t.Fatalf("panel scope = %+v", panel.Scope)
	}
	if len(panel.Evidence) == 0 {
		t.Fatal("expected historical evidence")
	}
	if !strings.Contains(panel.Answer, "2690") || !strings.Contains(panel.Answer, "36549") {
		t.Fatalf("answer missing historical values: %s", panel.Answer)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "sh-hpf-2025") {
		t.Fatalf("historical warnings = %+v", warnings)
	}
}

func TestCrossRegionComparisonMarksNotComparable(t *testing.T) {
	policy := mustLoadPolicy(t)
	views, err := retrieve.ResolveScopes(policy, "2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	request := retrieve.Request{Date: "2026-12-06", Question: "上海深圳 缴存基数 比例"}
	sh, _, _, err := retrieve.BuildPanel(policy, views, request, "CN-SH", now)
	if err != nil {
		t.Fatal(err)
	}
	sz, _, _, err := retrieve.BuildPanel(policy, views, request, "CN-SZ", now)
	if err != nil {
		t.Fatal(err)
	}
	comparison := retrieve.BuildComparison(policy, "2026-12-06", []string{"CN-SH", "CN-SZ"}, []domain.RegionPanel{sh, sz})
	if !comparison.CrossRegion || comparison.Comparable {
		t.Fatalf("comparison flags = %+v", comparison)
	}
	if comparison.Marker != retrieve.CrossRegionMarker {
		t.Fatalf("marker = %q", comparison.Marker)
	}
	var rateMax *domain.ComparisonDimension
	for i := range comparison.Dimensions {
		if comparison.Dimensions[i].Key == "rate.max" {
			rateMax = &comparison.Dimensions[i]
		}
	}
	if rateMax == nil || !rateMax.Different {
		t.Fatalf("rate.max dimension = %+v", rateMax)
	}
	values := []string{rateMax.Values[0].Value + rateMax.Values[0].Unit, rateMax.Values[1].Value + rateMax.Values[1].Unit}
	if values[0] != "7%" || values[1] != "12%" {
		t.Fatalf("rate values = %v", values)
	}
}
