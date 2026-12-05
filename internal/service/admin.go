package service

import (
	"fmt"

	"tooltrace/internal/provenance"
)

// Evict removes a result from the active cache and records the eviction in
// the lineage store. Historical relations are retained.
func (s *Service) Evict(resultID, reason string) error {
	envelope, ok := s.cache.Evict(resultID, reason)
	if !ok {
		return fmt.Errorf("result %q not found in cache", resultID)
	}
	s.store.RecordEviction(provenance.Eviction{
		CachePath: envelope.Provenance.CachePath,
		ResultID:  envelope.ID,
		Reason:    reason,
		EvictedAt: nowUTC(),
	})
	return nil
}

// Lineage returns the deduplicated relations and evictions.
func (s *Service) Lineage() provenance.Snapshot {
	return s.store.Snapshot()
}

// SaveLineage flushes the lineage JSON file.
func (s *Service) SaveLineage() error {
	return s.store.Save()
}
