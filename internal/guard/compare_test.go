package guard

import (
	"testing"
	"time"

	"runtimeguard/internal/domain"
)

func TestCompareSnapshotsDetectsScheduleChangesAndDelayedLaunch(t *testing.T) {
	now := time.Date(2026, 12, 6, 1, 0, 0, 0, time.UTC)
	first := now.Add(time.Hour)
	second := now.Add(2 * time.Hour)
	baseline := domain.NewSnapshot([]domain.Capability{{
		ID: "tool/index", Kind: domain.KindTool, Version: "v1", AvailableAt: &first,
	}}, now, 1)

	changes := compareSnapshots(baseline, []domain.Capability{{
		ID: "tool/index", Kind: domain.KindTool, Version: "v1", AvailableAt: &second,
	}}, now.Add(10*time.Minute))
	if len(changes) != 1 || changes[0].Kind != domain.ChangeDelayed {
		t.Fatalf("rescheduled delay changes = %+v", changes)
	}

	changes = compareSnapshots(baseline, []domain.Capability{{
		ID: "tool/index", Kind: domain.KindTool, Version: "v1",
	}}, now.Add(2*time.Hour))
	if len(changes) != 1 || changes[0].Kind != domain.ChangeModified ||
		changes[0].Reason != "delayed capability came online after startup snapshot" {
		t.Fatalf("online delay changes = %+v", changes)
	}
}
