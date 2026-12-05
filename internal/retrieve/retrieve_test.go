package retrieve_test

import (
	"errors"
	"testing"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/retrieve"
)

func testService(t *testing.T) *retrieve.Service {
	t.Helper()
	ds, err := dataset.Load()
	if err != nil {
		t.Fatalf("load embedded mock dataset: %v", err)
	}
	return retrieve.NewService(ds)
}

func date(s string) time.Time {
	t, err := time.ParseInLocation(domain.DateLayout, s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func ids(items []retrieve.Item) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		out[it.EvidenceID] = true
	}
	return out
}

func TestRetrieveExactComponentIsolation(t *testing.T) {
	svc := testService(t)
	res, err := svc.Retrieve(retrieve.Query{ComponentID: "icon-button", AsOf: date("2026-12-06")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range append(append([]retrieve.Item{}, res.Excerpts...), res.ExpiredItems...) {
		if it.ComponentID != "icon-button" {
			t.Fatalf("similar component leakage: got %s in icon-button result (%s)", it.ComponentID, it.EvidenceID)
		}
	}
	if res.Summary.ExcludedSimilar != 14 {
		t.Fatalf("expected 14 button records excluded as similar, got %d", res.Summary.ExcludedSimilar)
	}
	foundSimilarReason := false
	for _, f := range res.FilteredOut {
		if f.Reason == "similar_component_not_shared" && f.ComponentID == "button" {
			foundSimilarReason = true
		}
	}
	if !foundSimilarReason {
		t.Fatal("expected traceable similar-component exclusion records")
	}
	if len(res.Trace) < 6 {
		t.Fatalf("expected traced stages, got %d", len(res.Trace))
	}
}

func TestRetrieveReleaseDateAndExpiration(t *testing.T) {
	svc := testService(t)

	current, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2026-12-06")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	curIDs := ids(current.Excerpts)
	expIDs := ids(current.ExpiredItems)
	if !curIDs["EV-BTN-2001"] || !curIDs["EV-BTN-2006"] {
		t.Fatalf("expected 2.0.0 current excerpts, got %v", curIDs)
	}
	if !expIDs["EV-BTN-1401"] || !expIDs["EV-BTN-1001"] {
		t.Fatalf("expected 1.4.0/1.0.0 expired items, got %v", expIDs)
	}
	if curIDs["EV-BTN-2101"] {
		t.Fatal("future 2.1.0 evidence must be filtered by release date at 2026-12-06")
	}
	if current.Summary.ExcludedFuture != 1 {
		t.Fatalf("expected 1 future release excluded, got %d", current.Summary.ExcludedFuture)
	}
	for _, it := range current.ExpiredItems {
		if it.ExpiredReason == "" {
			t.Fatalf("expired item %s missing reason", it.EvidenceID)
		}
		if it.Source.SHA256 == "" || it.Source.Path == "" {
			t.Fatalf("item %s missing provenance", it.EvidenceID)
		}
	}

	historical, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2025-10-01")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hCur := ids(historical.Excerpts)
	hExp := ids(historical.ExpiredItems)
	if !hCur["EV-BTN-1401"] {
		t.Fatal("at 2025-10-01 button 1.4.0 must be current")
	}
	if !hExp["EV-BTN-1001"] {
		t.Fatal("at 2025-10-01 button 1.0.0 must be expired")
	}
	if hCur["EV-BTN-2001"] {
		t.Fatal("button 2.0.0 must not be visible before its release")
	}

	future, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2027-07-01")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ids(future.Excerpts)["EV-BTN-2101"] {
		t.Fatal("2.1.0 preview becomes visible after its release date")
	}
}

func TestRetrievePlatformScopeDifferences(t *testing.T) {
	svc := testService(t)
	mobile, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2026-12-06"), Platform: "mobile"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	desktop, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2026-12-06"), Platform: "desktop"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var mobileTarget *retrieve.Item
	for i := range mobile.Excerpts {
		if mobile.Excerpts[i].EvidenceID == "EV-BTN-2001" {
			mobileTarget = &mobile.Excerpts[i]
		}
	}
	if mobileTarget == nil || mobileTarget.Values["min_tap_target_dp"] != float64(48) {
		t.Fatalf("mobile 48dp rule missing: %+v", mobileTarget)
	}
	var desktopHeight *retrieve.Item
	for i := range desktop.Excerpts {
		if desktop.Excerpts[i].EvidenceID == "EV-BTN-2002" {
			desktopHeight = &desktop.Excerpts[i]
		}
	}
	if desktopHeight == nil || desktopHeight.Values["height_px"] != float64(36) {
		t.Fatalf("desktop 36px rule missing: %+v", desktopHeight)
	}
	for _, it := range mobile.Excerpts {
		if !it.AppliesToPlatform("mobile") {
			t.Fatalf("mobile result contains non-mobile evidence %s", it.EvidenceID)
		}
	}
}

func TestRetrieveErrors(t *testing.T) {
	svc := testService(t)
	if _, err := svc.Retrieve(retrieve.Query{AsOf: date("2026-12-06")}, nil); err == nil {
		t.Fatal("expected error for empty component_id")
	}
	_, err := svc.Retrieve(retrieve.Query{ComponentID: "btn", AsOf: date("2026-12-06")}, nil)
	if !errors.Is(err, domain.ErrUnknownComponent) {
		t.Fatalf("expected ErrUnknownComponent, got %v", err)
	}
	if _, err := svc.Retrieve(retrieve.Query{ComponentID: "button", AsOf: date("2026-12-06"), Platform: "watch"}, nil); err == nil {
		t.Fatal("expected unsupported platform error")
	}
}
