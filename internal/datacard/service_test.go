package datacard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testClock = time.Date(2026, 12, 6, 3, 0, 0, 0, time.FixedZone("CST", 8*3600))

func testSeed(t *testing.T) *Seed {
	t.Helper()
	seed, err := LoadSeed(filepath.Join("..", "..", "data"))
	if err != nil {
		t.Fatalf("load local seed: %v", err)
	}
	return seed
}

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	statePath := filepath.Join(t.TempDir(), "archive.json")
	service, err := NewService(testSeed(t), statePath, func() time.Time { return testClock })
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	return service, statePath
}

func fieldCard(t *testing.T, card DataCard, name string) FieldCard {
	t.Helper()
	for _, field := range card.Fields {
		if field.Name == name {
			return field
		}
	}
	t.Fatalf("field %q not found in card %s/%s", name, card.Dataset, card.SchemaVersion)
	return FieldCard{}
}

func bucketByCode(card DataCard, code string) (AnomalyBucket, bool) {
	for _, bucket := range card.AnomalyDistribution {
		if bucket.Code == code {
			return bucket, true
		}
	}
	return AnomalyBucket{}, false
}

func TestInitialCardRecordsMeaningQualityAndSources(t *testing.T) {
	service, statePath := newTestService(t)

	card, err := service.Card("orders", "v1")
	if err != nil {
		t.Fatalf("get v1 card: %v", err)
	}
	if len(card.Fields) != 6 {
		t.Fatalf("v1 field count = %d, want 6", len(card.Fields))
	}
	if card.Generation != 1 || card.Status != "generated" || !card.Active {
		t.Fatalf("unexpected initial card state: generation=%d status=%q active=%v",
			card.Generation, card.Status, card.Active)
	}

	amount := fieldCard(t, card, "order_amount")
	if amount.Meaning.Value != "订单应付金额，单位为分" || !strings.Contains(amount.Meaning.Source.ID, "orders-schema-v1") {
		t.Fatalf("meaning not recorded with source: %+v", amount.Meaning)
	}
	if amount.Meaning.Source.RecordedAt.IsZero() {
		t.Fatal("schema source recorded_at should be normalized from published_at")
	}
	if amount.Sensitivity.Value != "financial" || amount.Sensitivity.Source.ID == "" {
		t.Fatalf("sensitivity/source missing: %+v", amount.Sensitivity)
	}
	if amount.Owner.Value != "交易域-陈默" || amount.Owner.Source.ID == "" {
		t.Fatalf("owner/source missing: %+v", amount.Owner)
	}
	if amount.MissingStats.Missing != 3 || amount.MissingStats.Total != 300 ||
		amount.MissingStats.MissingRate != 0.01 || amount.MissingStats.Source.ID == "" {
		t.Fatalf("missing stats incorrect: %+v", amount.MissingStats)
	}
	if len(amount.QualityIssues) == 0 {
		t.Fatal("expected quality issues for amount field")
	}
	if !hasIssueCode(amount.QualityIssues, "NEGATIVE_AMOUNT") || !hasIssueCode(amount.QualityIssues, "MISSING_VALUES") {
		t.Fatalf("amount issues missing expected codes: %+v", amount.QualityIssues)
	}

	deprecated := fieldCard(t, card, "legacy_channel")
	if !deprecated.Deprecated || !hasIssueCode(deprecated.QualityIssues, "DEPRECATED_VALUE") ||
		!hasIssueCode(deprecated.QualityIssues, "DEPRECATED_FIELD") {
		t.Fatalf("deprecated field quality record incomplete: %+v", deprecated.QualityIssues)
	}

	if card.QualitySummary.MissingTotal != 283 {
		t.Fatalf("missing total = %d, want 283", card.QualitySummary.MissingTotal)
	}
	if card.QualitySummary.AnomalyTotal != 91 {
		t.Fatalf("anomaly total = %d, want 91", card.QualitySummary.AnomalyTotal)
	}
	bucket, ok := bucketByCode(card, "DEPRECATED_VALUE")
	if !ok || bucket.Count != 26 || bucket.Share != 0.2857 {
		t.Fatalf("deprecated anomaly distribution incorrect: %+v ok=%v", bucket, ok)
	}

	archiveBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read JSON archive: %v", err)
	}
	var archive Archive
	if err := json.Unmarshal(archiveBytes, &archive); err != nil {
		t.Fatalf("archive is not valid JSON: %v", err)
	}
	stored := archive.Cards["orders/v1"]
	if stored.Fields[2].Sensitivity.Value != "financial" ||
		stored.Fields[2].MissingStats.Missing != 3 || stored.Fields[2].Owner.Value == "" {
		t.Fatalf("JSON archive does not retain sensitivity/missing/owner: %+v", stored.Fields[2])
	}
}

func hasIssueCode(issues []QualityIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}
