// Package store keeps per-batch historical disposition records in memory.
// The store is the read model behind snapshot exports and consistency
// evaluations; every evaluated record, including rejected ones, is retained.
package store

import (
	"fmt"
	"sort"
	"sync"

	"riskguard/internal/policy"
)

// Batch holds every record produced during one evaluation run.
type Batch struct {
	ID        string          `json:"id"`
	Policy    policy.Version  `json:"policy"`
	CreatedAt string          `json:"createdAt"`
	Records   []policy.Record `json:"records"`
}

// Store is a concurrency-safe in-memory batch archive.
type Store struct {
	mu      sync.RWMutex
	batches map[string]*Batch
	order   []string
}

// New creates an empty store.
func New() *Store {
	return &Store{batches: make(map[string]*Batch)}
}

// Append adds records to a batch, creating it when first seen.
func (s *Store) Append(batchID string, version policy.Version, createdAt string, records []policy.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.batches[batchID]
	if !ok {
		batch = &Batch{ID: batchID, Policy: version, CreatedAt: createdAt}
		s.batches[batchID] = batch
		s.order = append(s.order, batchID)
	}
	batch.Records = append(batch.Records, records...)
}

// Get returns a copy of one batch.
func (s *Store) Get(batchID string) (Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	batch, ok := s.batches[batchID]
	if !ok {
		return Batch{}, fmt.Errorf("batch %q not found", batchID)
	}
	records := append([]policy.Record(nil), batch.Records...)
	return Batch{
		ID: batch.ID, Policy: batch.Policy,
		CreatedAt: batch.CreatedAt, Records: records,
	}, nil
}

// List returns batch summaries in insertion order.
func (s *Store) List() []Batch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Batch, 0, len(s.order))
	for _, id := range s.order {
		batch := s.batches[id]
		out = append(out, Batch{
			ID: batch.ID, Policy: batch.Policy,
			CreatedAt: batch.CreatedAt, Records: append([]policy.Record(nil), batch.Records...),
		})
	}
	return out
}

// SortedRecordIDs returns the record IDs of a batch in stable order, useful
// for deterministic snapshot output.
func SortedRecordIDs(records []policy.Record) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.Request.ID)
	}
	sort.Strings(ids)
	return ids
}
