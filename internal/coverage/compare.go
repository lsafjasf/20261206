package coverage

import (
	"errors"
	"time"

	"covergrid/internal/domain"
)

// ErrIncompatibleVersions 表示两份快照结构版本不同，结果不可直接比较。
var ErrIncompatibleVersions = errors.New("coverage: schema versions differ, snapshots are not directly comparable")

// Compare 在结构版本一致的前提下对照两次快照；
// 任何旧版本（schemaVersion 不同或为空）都会返回 ErrIncompatibleVersions。
func Compare(base, target *domain.CoverageSnapshot) (*domain.ComparisonReport, error) {
	if base == nil || target == nil {
		return nil, errors.New("coverage: compare requires two snapshots")
	}
	if base.SchemaVersion == "" || target.SchemaVersion == "" ||
		base.SchemaVersion != target.SchemaVersion {
		return nil, ErrIncompatibleVersions
	}

	report := &domain.ComparisonReport{
		SchemaVersion:  base.SchemaVersion,
		BaseRunID:      base.RunID,
		TargetRunID:    target.RunID,
		ComparedAt:     time.Now().UTC(),
		AllDeltas:      []domain.CellDelta{},
		GapsOpened:     []domain.CellDelta{},
		GapsClosed:     []domain.CellDelta{},
		PersistentGaps: []domain.CellDelta{},
	}

	for _, current := range target.Cells {
		prev, ok := findCell(base, current.Cell)
		if !ok {
			continue
		}
		delta := domain.CellDelta{
			Cell:            current.Cell,
			PreviousGap:     prev.Gap,
			CurrentGap:      current.Gap,
			EffectiveDelta:  current.EffectiveCount - prev.EffectiveCount,
			ConfidenceDelta: round2(current.AvgConfidence - prev.AvgConfidence),
		}
		switch {
		case !prev.IsGap() && current.IsGap():
			delta.GapOpened = true
			report.GapsOpened = append(report.GapsOpened, delta)
		case prev.IsGap() && !current.IsGap():
			delta.GapClosed = true
			report.GapsClosed = append(report.GapsClosed, delta)
		case prev.IsGap() && current.IsGap():
			delta.StillGap = true
			report.PersistentGaps = append(report.PersistentGaps, delta)
		}
		report.AllDeltas = append(report.AllDeltas, delta)
	}
	report.TotalEffectiveDelta = target.Totals.TotalEffective - base.Totals.TotalEffective
	return report, nil
}
