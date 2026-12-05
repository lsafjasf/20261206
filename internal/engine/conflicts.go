package engine

import (
	"sort"
	"strings"

	"regionpolicy/internal/conflict"
	"regionpolicy/internal/domain"
)

func (e *Engine) Bootstrap() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	stored, err := e.store.ListConflicts()
	if err != nil {
		return err
	}
	e.refreshConflictsLocked(stored)
	return e.archiveConflictsLocked()
}

func (e *Engine) ArchiveConflicts() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.archiveConflictsLocked()
}

func (e *Engine) refreshConflictsLocked(stored []domain.Conflict) {
	detected := conflict.Detect(e.policy, e.Clock())
	previous := make(map[string]domain.Conflict, len(e.conflicts)+len(stored))
	for _, item := range e.conflicts {
		previous[item.ID] = item
	}
	for _, item := range stored {
		previous[item.ID] = item
	}

	merged := make([]domain.Conflict, 0, len(detected)+len(previous))
	currentIDs := make(map[string]struct{}, len(detected))
	for _, item := range detected {
		currentIDs[item.ID] = struct{}{}
		if old, ok := previous[item.ID]; ok {
			if old.Status == domain.ConflictResolved {
				item.Status = domain.ConflictResolved
				item.Resolution = old.Resolution
				item.ResolvedAt = old.ResolvedAt
			}
			if !old.DetectedAt.IsZero() {
				item.DetectedAt = old.DetectedAt
			}
		}
		merged = append(merged, item)
	}
	for _, item := range e.conflicts {
		if _, ok := currentIDs[item.ID]; !ok {
			merged = append(merged, item)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].ID < merged[j].ID })
	e.conflicts = merged
}

func (e *Engine) archiveConflictsLocked() error {
	for i := range e.conflicts {
		item := e.conflicts[i]
		if err := e.store.SaveConflict(&item); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) ListConflicts() []domain.Conflict {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return append([]domain.Conflict(nil), e.conflicts...)
}

func (e *Engine) GetConflict(id string) (*domain.Conflict, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if item, ok := conflict.ByID(e.conflicts, id); ok {
		clone := *item
		clone.VersionIDs = append([]string(nil), item.VersionIDs...)
		clone.EvidenceIDs = append([]string(nil), item.EvidenceIDs...)
		clone.Sources = append([]domain.Source(nil), item.Sources...)
		clone.Details = append([]domain.ConflictDetail(nil), item.Details...)
		return &clone, nil
	}
	return nil, domain.NewNotFoundError("冲突来源", id)
}

func (e *Engine) ResolveConflict(id, resolution string) (*domain.Conflict, error) {
	resolution = strings.TrimSpace(resolution)
	if resolution == "" {
		return nil, domain.NewValidationError("冲突处理说明不能为空")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	target, ok := conflict.ByID(e.conflicts, id)
	if !ok {
		return nil, domain.NewNotFoundError("冲突来源", id)
	}
	conflict.ApplyResolution(target, resolution, e.Clock())
	if err := e.store.SaveConflict(target); err != nil {
		return nil, fmtErrorWrap(err, "归档冲突处理状态失败")
	}
	clone := *target
	clone.VersionIDs = append([]string(nil), target.VersionIDs...)
	clone.EvidenceIDs = append([]string(nil), target.EvidenceIDs...)
	clone.Sources = append([]domain.Source(nil), target.Sources...)
	clone.Details = append([]domain.ConflictDetail(nil), target.Details...)
	return &clone, nil
}

func fmtErrorWrap(err error, message string) error { return &engineError{message: message, err: err} }

type engineError struct {
	message string
	err     error
}

func (e *engineError) Error() string { return e.message + ": " + e.err.Error() }
func (e *engineError) Unwrap() error { return e.err }
