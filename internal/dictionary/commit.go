package dictionary

import (
	"fmt"
	"time"

	"termsvc/internal/domain"
)

// affectedParagraphs returns paragraph IDs containing any changed surface.
func (s *Service) affectedParagraphs(state *domain.MappingState, surfaces []string) ([]string, error) {
	paragraphs, err := s.store.LoadParagraphs()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, p := range paragraphs {
		if p.LanguagePair != state.LanguagePair || p.Domain != state.Domain {
			continue
		}
		for _, sf := range surfaces {
			if containsFold(p.Text, sf) {
				ids = append(ids, p.ID)
				break
			}
		}
	}
	return ids, nil
}

// commit snapshots the mapping into a new version archive, stores the
// rollback point, refreshes conflicts and re-runs only related queries.
func (s *Service) commit(state *domain.MappingState, trigger, auditID string,
	rollback *domain.RollbackPoint, changedSurfaces []string) (*domain.VersionArchive, error) {

	state.Version++
	state.Conflicts = DetectConflicts(state)
	state.UpdatedAt = time.Now().UTC()
	if state.Conflicts == nil {
		state.Conflicts = []domain.Conflict{}
	}
	if state.Quarantined == nil {
		state.Quarantined = []domain.Term{}
	}

	affected, err := s.affectedParagraphs(state, changedSurfaces)
	if err != nil {
		return nil, err
	}
	if affected == nil {
		affected = []string{}
	}

	termsCopy := append([]domain.Term(nil), state.Terms...)
	archive := &domain.VersionArchive{
		LanguagePair:       state.LanguagePair,
		Domain:             state.Domain,
		Version:            state.Version,
		CreatedAt:          state.UpdatedAt,
		Trigger:            trigger,
		Terms:              termsCopy,
		Quarantined:        append([]domain.Term{}, state.Quarantined...),
		Conflicts:          append([]domain.Conflict{}, state.Conflicts...),
		AffectedParagraphs: affected,
		RollbackPoint:      rollback,
		AuditID:            auditID,
	}
	if rollback != nil {
		if rollback.ArchiveFile == "" {
			rollback.ArchiveFile = s.store.ArchivePath(state.LanguagePair, state.Domain, rollback.Version)
		}
		archive.RollbackPoint = rollback
	}
	if _, err := s.store.SaveArchive(archive); err != nil {
		return nil, err
	}

	if err := s.store.SaveMapping(state); err != nil {
		return nil, err
	}

	if _, err := s.registry.RerunRelated(state, changedSurfaces, trigger); err != nil {
		return nil, fmt.Errorf("incremental rerun: %w", err)
	}
	return archive, nil
}

func containsFold(text, surface string) bool {
	return foldContains(text, surface)
}
