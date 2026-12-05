package recheck_test

import (
	"testing"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/recheck"
	"designspec/internal/retrieve"
)

func date(s string) time.Time {
	t, err := time.ParseInLocation(domain.DateLayout, s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestButtonSwitchRecheckScopesPages(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	svc := retrieve.NewService(ds)
	rep, err := recheck.Build(ds, svc, "button", "1.4.0", "2.0.0", date("2026-12-06"))
	if err != nil {
		t.Fatal(err)
	}

	byPage := map[string]recheck.PageRecheck{}
	for _, p := range rep.Pages {
		byPage[p.PageID] = p
	}

	mobile := byPage["page-checkout-mobile"]
	if mobile.Status != "recheck_required" {
		t.Fatalf("mobile checkout should be recheck_required, got %q", mobile.Status)
	}
	if len(mobile.RecheckItems) != 4 {
		t.Fatalf("mobile checkout expects 4 items, got %d: %+v", len(mobile.RecheckItems), mobile.RecheckItems)
	}
	keys := map[string]bool{}
	for _, it := range mobile.RecheckItems {
		keys[it.RuleKey+"@"+it.Platform] = true
		if it.CheckInstruction == "" {
			t.Fatal("recheck item missing instruction")
		}
	}
	if !keys["touch-target-size@mobile"] || !keys["checkout-cta-layout@mobile"] {
		t.Fatalf("missing expected mobile changes: %v", keys)
	}

	desktop := byPage["page-checkout-desktop"]
	if desktop.Status != "recheck_required" || len(desktop.RecheckItems) != 3 {
		t.Fatalf("desktop checkout expects 3 items, got status=%s items=%d", desktop.Status, len(desktop.RecheckItems))
	}

	settings := byPage["page-settings"]
	if settings.Status != "already_on_target" {
		t.Fatalf("settings already on 2.0.0 should be already_on_target, got %q", settings.Status)
	}

	if _, leaked := byPage["page-profile"]; leaked {
		t.Fatal("page-profile is bound only to similar icon-button and must not appear in button recheck")
	}
	if rep.Summary.RecheckRequired != 2 || rep.Summary.TotalCheckItems != 7 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
}

func TestIconButtonSwitchOnlyAffectsIconPages(t *testing.T) {
	ds, err := dataset.Load()
	if err != nil {
		t.Fatal(err)
	}
	svc := retrieve.NewService(ds)
	rep, err := recheck.Build(ds, svc, "icon-button", "1.1.0", "1.2.0", date("2026-12-06"))
	if err != nil {
		t.Fatal(err)
	}
	pageIDs := map[string]bool{}
	for _, p := range rep.Pages {
		pageIDs[p.PageID] = true
		if p.ComponentID != "icon-button" {
			t.Fatalf("unexpected component %s", p.ComponentID)
		}
	}
	if !pageIDs["page-checkout-mobile"] || !pageIDs["page-profile"] {
		t.Fatalf("icon-button pages missing: %v", pageIDs)
	}
	if pageIDs["page-checkout-desktop"] {
		t.Fatal("desktop checkout binds button only; must not be affected by icon-button switch")
	}
}
