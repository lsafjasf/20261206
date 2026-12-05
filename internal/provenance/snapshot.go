package provenance

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

func (s *Store) snapshotLocked() Snapshot {
	relations := make([]Relation, 0, len(s.relations))
	for _, rel := range s.relations {
		relations = append(relations, *rel)
	}
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].ResultID != relations[j].ResultID {
			return relations[i].ResultID < relations[j].ResultID
		}
		return relations[i].SourceID < relations[j].SourceID
	})

	evictions := make([]Eviction, 0, len(s.evictions))
	for _, ev := range s.evictions {
		evictions = append(evictions, *ev)
	}
	sort.Slice(evictions, func(i, j int) bool {
		return evictions[i].CachePath < evictions[j].CachePath
	})

	return Snapshot{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Relations:   relations,
		Evictions:   evictions,
	}
}

// Snapshot returns a stable, deduplicated view of the current lineage.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// Load reads a previously persisted snapshot back into the store, rebuilding
// the lookup indexes. Duplicate entries inside the file stay deduplicated.
func (s *Store) Load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read lineage snapshot: %w", err)
	}
	var snapshot Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("parse lineage snapshot: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.relations = make(map[relationKey]*Relation)
	s.pathIndex = make(map[string]relationKey)
	s.evictions = make(map[string]*Eviction)

	for _, rel := range snapshot.Relations {
		key := relationKey{rel.ResultID, rel.SourceID}
		if _, exists := s.relations[key]; exists {
			continue
		}
		cp := rel
		s.relations[key] = &cp
		s.pathIndex[rel.CachePath] = key
	}
	for _, ev := range snapshot.Evictions {
		if _, exists := s.evictions[ev.CachePath]; exists {
			continue
		}
		cp := ev
		s.evictions[ev.CachePath] = &cp
		delete(s.pathIndex, ev.CachePath)
	}
	return nil
}
