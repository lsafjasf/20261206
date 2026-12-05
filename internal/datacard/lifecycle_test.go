package datacard

import (
	"testing"
)

func findFieldCard(card DataCard, name string) (FieldCard, bool) {
	for _, field := range card.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return FieldCard{}, false
}

func TestSchemaVersionChangeRegeneratesCardsForDeletedAndUnitFields(t *testing.T) {
	service, _ := newTestService(t)

	diff, err := service.Diff("orders", "v1", "v2")
	if err != nil {
		t.Fatalf("compare v1/v2: %v", err)
	}
	if len(diff.RemovedFields) != 1 || diff.RemovedFields[0] != "legacy_channel" {
		t.Fatalf("removed fields = %+v, want legacy_channel", diff.RemovedFields)
	}
	if len(diff.UnitChanges) != 2 {
		t.Fatalf("unit changes = %+v, want amount and duration", diff.UnitChanges)
	}

	card, err := service.Card("orders", "v2")
	if err != nil {
		t.Fatalf("get v2 card: %v", err)
	}
	if len(card.Fields) != 5 {
		t.Fatalf("v2 fields = %d, want 5", len(card.Fields))
	}
	if _, ok := findFieldCard(card, "legacy_channel"); ok {
		t.Fatal("deleted legacy_channel still appears in regenerated v2 card")
	}
	amount := fieldCard(t, card, "order_amount")
	if amount.Unit != "yuan" || amount.PreviousUnit != "fen" || !amount.UnitChanged {
		t.Fatalf("amount unit transition incorrect: %+v", amount)
	}
	if !hasIssueCode(amount.QualityIssues, "UNIT_CHANGED") {
		t.Fatalf("unit change quality issue missing: %+v", amount.QualityIssues)
	}
	duration := fieldCard(t, card, "delivery_duration")
	if duration.Unit != "s" || duration.PreviousUnit != "ms" || !duration.UnitChanged {
		t.Fatalf("duration unit transition incorrect: %+v", duration)
	}
	if card.Diff == nil || len(card.Diff.BreakingChanges) < 3 {
		t.Fatalf("card diff missing breaking changes: %+v", card.Diff)
	}
}

func TestRollbackRecomputesOldCardWithoutOverwritingHumanNote(t *testing.T) {
	service, _ := newTestService(t)
	humanNote := "回滚保护：legacy_channel 是旧渠道口径，人工说明不得被自动重算覆盖。"

	_, _, err := service.PatchSegment("orders", "v1", "legacy_channel", string(SegmentManualNote),
		SegmentPatchRequest{Actor: "data-steward-wu", Value: humanNote, Reason: "回滚前保留人工解释"})
	if err != nil {
		t.Fatalf("add human note: %v", err)
	}

	activated, event, err := service.ActivateVersion("orders", "v2", ControlRequest{
		Actor:  "governance-lin",
		Reason: "发布 v2 表结构",
	})
	if err != nil {
		t.Fatalf("activate v2: %v", err)
	}
	if activated.Generation != 2 || activated.RecomputeReason != "schema_activation:v1->v2" || !activated.Active {
		t.Fatalf("activation card state incorrect: generation=%d reason=%q active=%v",
			activated.Generation, activated.RecomputeReason, activated.Active)
	}
	if event.Type != "schema_activation" || event.Actor != "governance-lin" {
		t.Fatalf("activation event incorrect: %+v", event)
	}

	dataset, err := service.Dataset("orders")
	if err != nil {
		t.Fatalf("get dataset: %v", err)
	}
	if dataset.ActiveVersion != "v2" {
		t.Fatalf("active version = %q, want v2", dataset.ActiveVersion)
	}
	v1AfterActivation, err := service.Card("orders", "v1")
	if err != nil {
		t.Fatalf("get v1 after activation: %v", err)
	}
	if v1AfterActivation.Active {
		t.Fatal("v1 card should be inactive after v2 activation")
	}

	rolledBack, rollbackEvent, err := service.RollbackVersion("orders", "v1", ControlRequest{
		Actor:  "governance-lin",
		Reason: "下游兼容性问题，回滚对照表",
	})
	if err != nil {
		t.Fatalf("rollback to v1: %v", err)
	}
	if rolledBack.Generation != 3 {
		t.Fatalf("rolled-back generation = %d, want 3", rolledBack.Generation)
	}
	if rolledBack.RecomputeReason != "schema_rollback:v2->v1" || rolledBack.Status != "recomputed" || !rolledBack.Active {
		t.Fatalf("rollback card metadata incorrect: %+v", rolledBack)
	}
	legacy, ok := findFieldCard(rolledBack, "legacy_channel")
	if !ok {
		t.Fatal("rolled-back v1 card did not restore deleted field")
	}
	if legacy.ManualNote == nil || legacy.ManualNote.Value != humanNote {
		t.Fatalf("human note lost after rollback recompute: %+v", legacy.ManualNote)
	}
	if rollbackEvent.Type != "schema_rollback" || rollbackEvent.Version != "v1" {
		t.Fatalf("rollback event incorrect: %+v", rollbackEvent)
	}
	unitChanges, ok := rollbackEvent.Details["unit_changes"].([]UnitChange)
	if !ok || len(unitChanges) != 2 {
		t.Fatalf("rollback event unit changes = %#v", rollbackEvent.Details["unit_changes"])
	}

	dataset, _ = service.Dataset("orders")
	if dataset.ActiveVersion != "v1" {
		t.Fatalf("active version after rollback = %q, want v1", dataset.ActiveVersion)
	}
	_, _, err = service.RollbackVersion("orders", "v1", ControlRequest{Actor: "tester"})
	assertAPIStatus(t, err, 409)
}

func TestPublishedSchemaWithDeletionAndUnitChangeGeneratesCard(t *testing.T) {
	service, _ := newTestService(t)
	v2, err := service.Schema("orders", "v2")
	if err != nil {
		t.Fatalf("get v2 schema: %v", err)
	}
	v3 := v2
	v3.Version = "v3"
	v3.ParentVersion = "v2"
	v3.ChangeSummary = "删除优惠券字段；配送耗时单位由秒改为分钟"
	v3.ChangeSource = SourceRef{Type: "manual_control", ID: "test-v3-source", RecordedAt: testClock}
	fields := make([]FieldSchema, 0, len(v3.Fields))
	for _, field := range v3.Fields {
		if field.Name == "coupon_code" {
			continue
		}
		if field.Name == "delivery_duration" {
			field.Unit = "min"
			field.Meaning = "从下单到签收的耗时，单位为分钟"
		}
		fields = append(fields, field)
	}
	v3.Fields = fields

	published, card, err := service.PublishSchema(v3, "tester")
	if err != nil {
		t.Fatalf("publish v3: %v", err)
	}
	if published.Version != "v3" || card.Generation != 1 || len(card.Fields) != 4 {
		t.Fatalf("published card incorrect: schema=%s generation=%d fields=%d",
			published.Version, card.Generation, len(card.Fields))
	}
	if _, ok := findFieldCard(card, "coupon_code"); ok {
		t.Fatal("coupon_code should be absent after field deletion")
	}
	duration := fieldCard(t, card, "delivery_duration")
	if duration.Unit != "min" || duration.PreviousUnit != "s" || !duration.UnitChanged {
		t.Fatalf("published unit change not reflected: %+v", duration)
	}
	if card.Diff == nil || !containsString(card.Diff.RemovedFields, "coupon_code") {
		t.Fatalf("v3 diff should record coupon_code removal: %+v", card.Diff)
	}

	activated, _, err := service.ActivateVersion("orders", "v3", ControlRequest{Actor: "tester"})
	if err != nil {
		t.Fatalf("activate v3: %v", err)
	}
	if activated.Generation != 2 || !activated.Active {
		t.Fatalf("v3 activation regeneration incorrect: generation=%d active=%v",
			activated.Generation, activated.Active)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
