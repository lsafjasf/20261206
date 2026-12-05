package dictionary

import (
	"fmt"

	"termsvc/internal/domain"
)

// Versions lists archived version numbers for a mapping.
func (s *Service) Versions(languagePair, dom string) ([]int, error) {
	if _, err := s.GetMapping(languagePair, dom); err != nil {
		return nil, err
	}
	return s.store.ListArchiveVersions(languagePair, dom)
}

// Archive returns one archived version including conflicts, affected
// paragraphs and its rollback point.
func (s *Service) Archive(languagePair, dom string, version int) (*domain.VersionArchive, error) {
	a, err := s.store.LoadArchive(languagePair, dom, version)
	if err != nil {
		return nil, fmt.Errorf("archive v%d: %w", version, err)
	}
	return a, nil
}

// Rollback restores a mapping to an archived version, writes a new archive
// whose rollback point names the restored archive, and re-tags every related
// recall result with the previous mapping version.
func (s *Service) Rollback(languagePair, dom string, targetVersion int, actor, note string) (*domain.VersionArchive, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.LoadMapping(languagePair, dom)
	if err != nil {
		return nil, fmt.Errorf("%w: %s/%s", ErrMappingNotFound, languagePair, dom)
	}
	target, err := s.store.LoadArchive(languagePair, dom, targetVersion)
	if err != nil {
		return nil, fmt.Errorf("rollback target: %w", err)
	}

	previousVersion := state.Version
	surfaces := allSurfaces(state)
	queries, err := s.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	previousRuns := map[string]int{}
	for _, q := range queries {
		if q.LanguagePair == languagePair && q.Domain == dom && q.LastRun != nil {
			previousRuns[q.ID] = q.LastRun.Version
		}
	}
	state.Terms = append([]domain.Term(nil), target.Terms...)
	state.Quarantined = append([]domain.Term(nil), target.Quarantined...)
	state.Conflicts = append([]domain.Conflict(nil), target.Conflicts...)

	auditID, err := s.audit(ApprovalRequest{
		LanguagePair: languagePair,
		Domain:       dom,
		Actor:        actor,
		Note:         note,
	}, "rollback", map[string]any{
		"fromVersion": previousVersion,
		"toVersion":   targetVersion,
	})
	if err != nil {
		return nil, err
	}

	archive, err := s.commit(state, domain.TriggerRollback, auditID, &domain.RollbackPoint{
		Version:     targetVersion,
		ArchiveFile: s.store.ArchivePath(languagePair, dom, targetVersion),
	}, surfaces)
	if err != nil {
		return nil, err
	}

	if _, err := s.registry.RetagForRollbackWithBaseline(state, previousRuns); err != nil {
		return nil, fmt.Errorf("rollback retag: %w", err)
	}
	return archive, nil
}

// ResolveConflict marks a conflict as resolved via the audited approval flow
// (typically after locking a single preferred translation).
func (s *Service) ResolveConflict(languagePair, dom, conflictID, actor, note string) (*domain.MappingState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.LoadMapping(languagePair, dom)
	if err != nil {
		return nil, err
	}
	found := false
	for i := range state.Conflicts {
		if state.Conflicts[i].ID == conflictID {
			state.Conflicts[i].Resolved = true
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("conflict %s: %w", conflictID, ErrTermNotFound)
	}
	auditID, err := s.audit(ApprovalRequest{
		LanguagePair: languagePair,
		Domain:       dom,
		Actor:        actor,
		Note:         note,
	}, "resolve-conflict", map[string]any{"conflictId": conflictID})
	if err != nil {
		return nil, err
	}
	if _, err := s.commit(state, "resolve-conflict", auditID, s.rollbackPoint(state), nil); err != nil {
		return nil, err
	}
	return state, nil
}

func allSurfaces(state *domain.MappingState) []string {
	seen := map[string]bool{}
	var out []string
	collect := func(terms []domain.Term) {
		for _, t := range terms {
			for _, sf := range t.Surfaces() {
				if !seen[sf] {
					seen[sf] = true
					out = append(out, sf)
				}
			}
		}
	}
	collect(state.Terms)
	collect(state.Quarantined)
	return out
}
