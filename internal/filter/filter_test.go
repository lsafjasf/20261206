package filter

import (
	"testing"
	"time"

	"retrievalplan/internal/domain"
)

func TestNormalizeAliasesAndDuplicateIDs(t *testing.T) {
	conditions, err := Normalize([]domain.Condition{
		{ID: "scope", Field: "tenant_id", Operator: "=", Values: []string{"acme"}},
		{Field: "status", Operator: "one_of", Values: []string{"open", "pending"}},
		{ID: "scope", Field: "region", Operator: "in", Values: []string{"CN"}},
	})
	if err != nil {
		t.Fatalf("Normalize returned error: %v", err)
	}
	if conditions[0].Field != "tenant" || conditions[0].Operator != domain.OpEquals {
		t.Fatalf("tenant alias not normalized: %#v", conditions[0])
	}
	if conditions[1].ID != "status-in" {
		t.Fatalf("expected generated id status-in, got %q", conditions[1].ID)
	}
	if conditions[2].ID != "scope-2" {
		t.Fatalf("expected duplicate id to become scope-2, got %q", conditions[2].ID)
	}
}

func TestNormalizeRejectsUnknownField(t *testing.T) {
	_, err := Normalize([]domain.Condition{
		{Field: "password_hash", Operator: "eq", Values: []string{"secret"}},
	})
	if err == nil {
		t.Fatal("expected unsupported field error")
	}
}

func TestNormalizeRejectsOperatorFieldMismatch(t *testing.T) {
	if _, err := Normalize([]domain.Condition{
		{Field: "amount", Operator: "contains", Values: []string{"10"}},
	}); err == nil {
		t.Fatal("expected contains/amount mismatch to be rejected")
	}
	if _, err := Normalize([]domain.Condition{
		{Field: "status", Operator: "between", Values: []string{"open", "closed"}},
	}); err == nil {
		t.Fatal("expected between/status mismatch to be rejected")
	}
}

func TestEvaluateTypedFilters(t *testing.T) {
	record := domain.Record{
		ID: "doc-1", Tenant: "acme", Status: "open", Region: "CN",
		Owner: "alice", CreatedAt: time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC),
		Amount: 42.5, Tags: []string{"billing", "fraud"},
	}
	conditions, err := Normalize([]domain.Condition{
		{Field: "tenant", Operator: "eq", Values: []string{"ACME"}},
		{Field: "amount", Operator: "between", Values: []string{"40", "50"}},
		{Field: "created_at", Operator: "between", Values: []string{"2025-01-01", "2025-12-31"}},
		{Field: "tags", Operator: "contains", Values: []string{"fraud"}},
	})
	if err != nil {
		t.Fatalf("Normalize returned error: %v", err)
	}
	matched, failures := Evaluate(record, conditions)
	if !matched || len(failures) != 0 {
		t.Fatalf("expected match, got matched=%v failures=%v", matched, failures)
	}
}

func TestEvaluateReportsMalformedRecord(t *testing.T) {
	record := domain.Record{
		ID: "doc-bad", Amount: "n/a", Defects: []string{"amount"},
	}
	matched, failures := Evaluate(record, []domain.Condition{{
		ID: "amount", Field: "amount", Operator: domain.OpEquals, Values: []string{"42"},
	}})
	if matched || len(failures) != 1 {
		t.Fatalf("expected malformed record failure, got matched=%v failures=%#v", matched, failures)
	}
	if failures[0].RecordID != "doc-bad" || failures[0].Field != "amount" {
		t.Fatalf("unexpected failure: %#v", failures[0])
	}
}

func TestCompareDetectsRemovedAndWeakenedFilters(t *testing.T) {
	base, err := Normalize([]domain.Condition{
		{ID: "tenant", Field: "tenant", Operator: "eq", Values: []string{"acme"}},
		{ID: "window", Field: "created_at", Operator: "between", Values: []string{"2025-01-01", "2025-12-31"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := Normalize([]domain.Condition{
		{ID: "window", Field: "created_at", Operator: "gte", Values: []string{"2025-06-01"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	changes, broad := CompareConditions(base, next)
	if len(changes) != 2 {
		t.Fatalf("expected removal and change, got %#v", changes)
	}
	if len(broad) < 2 {
		t.Fatalf("expected broad conditions for removal and weakening, got %#v", broad)
	}
	if AllBroadConfirmed(broad, nil) {
		t.Fatal("nil confirmations should not satisfy broad gate")
	}
}

func TestBroadFingerprintsAreStable(t *testing.T) {
	left := domain.Condition{ID: "one", Field: "tenant", Operator: domain.OpEquals, Values: []string{"b", "a"}}
	right := domain.Condition{ID: "two", Field: "tenant", Operator: domain.OpEquals, Values: []string{"a", "b"}}
	if ConditionFingerprint(left) != ConditionFingerprint(right) {
		t.Fatal("fingerprint should not depend on filter id or value order")
	}
	if FilterHash([]domain.Condition{left}) != FilterHash([]domain.Condition{right}) {
		t.Fatal("filter hash should not depend on filter id or value order")
	}
}

func TestCompareDetectsWidenedTimeBound(t *testing.T) {
	base, err := Normalize([]domain.Condition{
		{ID: "recent", Field: "created_at", Operator: "gte", Values: []string{"2025-06-01"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := Normalize([]domain.Condition{
		{ID: "recent", Field: "created_at", Operator: "gte", Values: []string{"2025-01-01"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	changes, _ := CompareConditions(base, next)
	if len(changes) != 1 || !changes[0].Broadening {
		t.Fatalf("expected widened time bound to be reported as broadening: %#v", changes)
	}
}

func TestFilterHashIsStableForDuplicateFieldOrder(t *testing.T) {
	left := []domain.Condition{
		{ID: "a", Field: "status", Operator: domain.OpIn, Values: []string{"open"}},
		{ID: "b", Field: "status", Operator: domain.OpIn, Values: []string{"closed"}},
	}
	right := []domain.Condition{
		{ID: "b", Field: "status", Operator: domain.OpIn, Values: []string{"closed"}},
		{ID: "a", Field: "status", Operator: domain.OpIn, Values: []string{"open"}},
	}
	if FilterHash(left) != FilterHash(right) {
		t.Fatal("filter hash should be stable for identical duplicate-field conditions")
	}
}
