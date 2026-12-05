package datacard

import (
	"errors"
	"testing"
	"time"
)

func TestSegmentRevisionsPersistAndRebuildPreserveHumanText(t *testing.T) {
	service, statePath := newTestService(t)
	humanNote := "人工说明：金额为分口径，跨系统对账前必须保留原始单位。"

	card, revision, err := service.PatchSegment(
		"orders", "v1", "order_amount", string(SegmentManualNote),
		SegmentPatchRequest{Actor: "steward-lin", Value: humanNote, Reason: "补充人工口径"})
	if err != nil {
		t.Fatalf("patch manual note: %v", err)
	}
	if card.Generation != 2 {
		t.Fatalf("generation after first patch = %d, want 2", card.Generation)
	}
	amount := fieldCard(t, card, "order_amount")
	if amount.ManualNote == nil || amount.ManualNote.Value != humanNote ||
		!amount.ManualNote.Manual || amount.ManualNote.UpdatedBy != "steward-lin" {
		t.Fatalf("manual note not applied: %+v", amount.ManualNote)
	}
	if revision.PreviousValue != "" || revision.ID == "" || revision.Generation != 2 {
		t.Fatalf("revision record incomplete: %+v", revision)
	}

	humanMeaning := "人工修订：订单应付金额（分），以交易流水为准"
	card, _, err = service.PatchSegment("orders", "v1", "order_amount", string(SegmentMeaning),
		SegmentPatchRequest{Actor: "governance-chen", Value: humanMeaning, Reason: "单位口径人工确认"})
	if err != nil {
		t.Fatalf("patch meaning: %v", err)
	}
	amount = fieldCard(t, card, "order_amount")
	if amount.Meaning.Value != humanMeaning || !amount.Meaning.Manual ||
		amount.Meaning.UpdatedBy != "governance-chen" || amount.Meaning.RevisionID == "" {
		t.Fatalf("manual meaning not applied: %+v", amount.Meaning)
	}

	card, _, err = service.PatchSegment("orders", "v1", "order_amount", string(SegmentSensitive),
		SegmentPatchRequest{Actor: "security-wu", Value: string(SensitivityRestricted), Reason: "金额字段提级"})
	if err != nil {
		t.Fatalf("patch sensitivity: %v", err)
	}
	amount = fieldCard(t, card, "order_amount")
	if amount.Sensitivity.Value != string(SensitivityRestricted) || !amount.Sensitivity.Manual {
		t.Fatalf("sensitivity revision not applied: %+v", amount.Sensitivity)
	}

	_, _, err = service.PatchSegment("orders", "v1", "order_amount", "unknown_segment",
		SegmentPatchRequest{Actor: "tester", Value: "x"})
	assertAPIStatus(t, err, 400)

	_, _, err = service.PatchSegment("orders", "v1", "missing_field", string(SegmentOwner),
		SegmentPatchRequest{Actor: "tester", Value: "owner"})
	assertAPIStatus(t, err, 404)

	_, _, err = service.PatchSegment("orders", "v1", "order_amount", string(SegmentSensitive),
		SegmentPatchRequest{Actor: "tester", Value: "top-secret"})
	assertAPIStatus(t, err, 400)

	reloaded, err := NewService(testSeed(t), statePath, func() time.Time { return testClock })
	if err != nil {
		t.Fatalf("reload archive: %v", err)
	}
	card, err = reloaded.Card("orders", "v1")
	if err != nil {
		t.Fatalf("read reloaded card: %v", err)
	}
	amount = fieldCard(t, card, "order_amount")
	if amount.ManualNote == nil || amount.ManualNote.Value != humanNote {
		t.Fatalf("manual note was not persisted: %+v", amount.ManualNote)
	}
	if amount.Meaning.Value != humanMeaning || amount.Sensitivity.Value != string(SensitivityRestricted) {
		t.Fatalf("manual segments were not persisted: meaning=%q sensitivity=%q",
			amount.Meaning.Value, amount.Sensitivity.Value)
	}

	rebuilt, event, err := reloaded.RebuildCard("orders", "v1", "reviewer-zhao")
	if err != nil {
		t.Fatalf("rebuild card: %v", err)
	}
	if rebuilt.Generation != 5 {
		t.Fatalf("rebuild generation = %d, want 5", rebuilt.Generation)
	}
	if rebuilt.RecomputeReason != "manual_rebuild" || rebuilt.Status != "recomputed" {
		t.Fatalf("rebuild metadata incorrect: reason=%q status=%q", rebuilt.RecomputeReason, rebuilt.Status)
	}
	amount = fieldCard(t, rebuilt, "order_amount")
	if amount.ManualNote == nil || amount.ManualNote.Value != humanNote {
		t.Fatalf("automatic rebuild overwrote manual note: %+v", amount.ManualNote)
	}
	if amount.Meaning.Value != humanMeaning || amount.Sensitivity.Value != string(SensitivityRestricted) {
		t.Fatalf("automatic rebuild overwrote controlled manual segments")
	}
	if amount.MissingStats.Missing != 3 || amount.MissingStats.Total != 300 {
		t.Fatalf("automatic missing stats were not recomputed: %+v", amount.MissingStats)
	}
	if event.Type != "card_rebuild" || event.Actor != "reviewer-zhao" {
		t.Fatalf("rebuild event incorrect: %+v", event)
	}

	revisions := reloaded.Revisions("orders", "v1", "order_amount")
	if len(revisions) < 3 {
		t.Fatalf("revision history count = %d, want at least 3", len(revisions))
	}
}

func assertAPIStatus(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected API error status %d, got nil", want)
	}
	var apiError *APIError
	if !errors.As(err, &apiError) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiError.Status != want {
		t.Fatalf("status = %d, want %d (code=%s message=%s)", apiError.Status, want, apiError.Code, apiError.Message)
	}
}
