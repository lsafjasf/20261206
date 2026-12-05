package provenance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type relationKey struct {
	resultID string
	sourceID string
}

// Store keeps the deduplicated lineage index and mirrors it to a JSON file.
type Store struct {
	mu        sync.Mutex
	path      string
	relations map[relationKey]*Relation
	pathIndex map[string]relationKey
	evictions map[string]*Eviction
}

func NewStore(path string) *Store {
	return &Store{
		path:      path,
		relations: make(map[relationKey]*Relation),
		pathIndex: make(map[string]relationKey),
		evictions: make(map[string]*Eviction),
	}
}

// UpsertRelation inserts a relation once. Repeated calls for the same
// result/source pair are deduplicated and never overwrite first-seen data.
func (s *Store) UpsertRelation(rel Relation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := relationKey{rel.ResultID, rel.SourceID}
	if _, exists := s.relations[key]; exists {
		return
	}
	cp := rel
	s.relations[key] = &cp
	s.pathIndex[rel.CachePath] = key
}

// RegisterHit counts a cache hit against the relation that owns path.
func (s *Store) RegisterHit(cachePath string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.pathIndex[cachePath]
	if !ok {
		return false
	}
	s.relations[key].Hits++
	return true
}

// RelationAt returns the relation currently registered for cachePath.
func (s *Store) RelationAt(cachePath string) (Relation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.pathIndex[cachePath]
	if !ok {
		return Relation{}, false
	}
	return *s.relations[key], true
}

// RecordEviction stores an eviction once per cache path; duplicates are
// ignored so retries cannot inflate the eviction list.
func (s *Store) RecordEviction(ev Eviction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.evictions[ev.CachePath]; exists {
		return
	}
	cp := ev
	s.evictions[ev.CachePath] = &cp
	delete(s.pathIndex, ev.CachePath)
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }

var errStorePath = errors.New("provenance store path is empty")

// Save writes the deduplicated snapshot atomically as pretty JSON.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return errStorePath
	}
	snapshot := s.snapshotLocked()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal lineage snapshot: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create lineage directory: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write lineage snapshot: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("commit lineage snapshot: %w", err)
	}
	return nil
}
