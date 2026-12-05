package coverage

import (
	"errors"
	"testing"

	"covergrid/internal/domain"
)

func TestCompareRejectsDifferentSchemaVersions(t *testing.T) {
	base := NewAnalyzer(nil).Build(domain.Run{RunID: "run-0001"})
	target := NewAnalyzer([]*domain.CoverageSnapshot{base}).Build(domain.Run{RunID: "run-0002"})

	// 模拟旧版本产物：schemaVersion 与当前不一致。
	old := *base
	old.SchemaVersion = "covergrid/v1"

	if _, err := Compare(&old, target); !errors.Is(err, ErrIncompatibleVersions) {
		t.Fatalf("want ErrIncompatibleVersions, got %v", err)
	}

	empty := *base
	empty.SchemaVersion = ""
	if _, err := Compare(&empty, target); !errors.Is(err, ErrIncompatibleVersions) {
		t.Fatalf("empty schema version must be rejected, got %v", err)
	}
}

func TestCompareTracksGapLifecycle(t *testing.T) {
	gapKey := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskCritical}
	closeKey := domain.CellKey{Language: domain.LangZH, Task: domain.TaskSummary, Risk: domain.RiskLow}

	base := NewAnalyzer(nil).Build(domain.Run{RunID: "run-0001"})
	secondCands := effectiveBatch("run-0002", closeKey, domain.QuotaFor(closeKey.Risk), 0.9)
	target := NewAnalyzer([]*domain.CoverageSnapshot{base}).Build(domain.Run{
		RunID:      "run-0002",
		Candidates: secondCands,
	})

	report, err := Compare(base, target)
	if err != nil {
		t.Fatalf("compare same version: %v", err)
	}
	if report.TotalEffectiveDelta != domain.QuotaFor(closeKey.Risk) {
		t.Fatalf("effective delta = %d", report.TotalEffectiveDelta)
	}
	foundClosed := false
	for _, delta := range report.GapsClosed {
		if delta.Cell == closeKey {
			foundClosed = true
		}
	}
	if !foundClosed {
		t.Fatalf("closed gap for %s not reported", closeKey)
	}
	foundPersistent := false
	for _, delta := range report.PersistentGaps {
		if delta.Cell == gapKey {
			foundPersistent = true
		}
	}
	if !foundPersistent {
		t.Fatalf("persistent gap for %s not reported", gapKey)
	}
}
