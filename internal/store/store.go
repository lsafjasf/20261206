// Package store is the in-memory, concurrency-safe system of record.
// Every mutating operation appends an audit entry and bumps a version.
package store

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"datasentinel/internal/domain"
)

var (
	ErrSampleNotFound    = errors.New("sample not found")
	ErrBenchmarkNotFound = errors.New("benchmark not found")
)

// AuditEntry records one state-changing operation.
type AuditEntry struct {
	ID        int       `json:"id"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	TargetID  string    `json:"target_id"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// Store holds all pipeline state.
type Store struct {
	mu            sync.RWMutex
	samples       map[string]*domain.Sample
	clusters      map[string]*domain.Cluster
	benchmarks    map[string]*domain.Benchmark
	notifications []domain.Notification
	audit         []AuditEntry
	clock         func() time.Time
	nextAudit     int
}

func New(clock func() time.Time) *Store {
	if clock == nil {
		clock = time.Now
	}
	return &Store{
		samples:    make(map[string]*domain.Sample),
		clusters:   make(map[string]*domain.Cluster),
		benchmarks: make(map[string]*domain.Benchmark),
		clock:      clock,
	}
}

func (s *Store) now() time.Time { return s.clock() }

func (s *Store) auditf(actor, action, target, reason string) {
	s.nextAudit++
	s.audit = append(s.audit, AuditEntry{
		ID: s.nextAudit, Actor: actor, Action: action,
		TargetID: target, Reason: reason, CreatedAt: s.now(),
	})
}

// AddSample inserts a new sample at version 1 with an initial revision.
func (s *Store) AddSample(sample *domain.Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	sample.CreatedAt, sample.UpdatedAt = now, now
	sample.Version = 1
	sample.History = []domain.Revision{{
		Version: 1, Content: sample.Content, Status: sample.Status,
		Reason: "ingested", Actor: "system", UpdatedAt: now,
	}}
	s.samples[sample.ID] = sample
	s.auditf("system", "sample.ingest", sample.ID,
		fmt.Sprintf("origin=%s", sample.Provenance.Origin))
}

// GetSample returns a defensive copy so callers cannot mutate state.
func (s *Store) GetSample(id string) (domain.Sample, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sp, ok := s.samples[id]
	if !ok {
		return domain.Sample{}, ErrSampleNotFound
	}
	return *sp, nil
}

func (s *Store) ListSamples() []domain.Sample {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Sample, 0, len(s.samples))
	for _, sp := range s.samples {
		out = append(out, *sp)
	}
	return out
}

// ReplaceContent models an operator replacing one duplicate copy. It bumps
// the sample version and recomputes the fingerprint, but intentionally
// cannot clear cluster contamination by itself.
func (s *Store) ReplaceContent(id, content string, fp domain.Fingerprint, actor string) (domain.Sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp, ok := s.samples[id]
	if !ok {
		return domain.Sample{}, ErrSampleNotFound
	}
	sp.Version++
	sp.Content = content
	sp.Fingerprint = fp
	sp.UpdatedAt = s.now()
	sp.History = append(sp.History, domain.Revision{
		Version: sp.Version, Content: content, Status: sp.Status,
		Reason: "content replaced (single copy)", Actor: actor, UpdatedAt: sp.UpdatedAt,
	})
	s.auditf(actor, "sample.replace", id, "single-copy replacement; cluster still contaminated")
	return *sp, nil
}

// SetStatus moves a sample through quarantine / withdrawal and records why.
func (s *Store) SetStatus(id string, status domain.SampleStatus, actor, reason string) (domain.Sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp, ok := s.samples[id]
	if !ok {
		return domain.Sample{}, ErrSampleNotFound
	}
	sp.Version++
	sp.Status = status
	sp.UpdatedAt = s.now()
	sp.History = append(sp.History, domain.Revision{
		Version: sp.Version, Content: sp.Content, Status: status,
		Reason: reason, Actor: actor, UpdatedAt: sp.UpdatedAt,
	})
	s.auditf(actor, "sample.status."+string(status), id, reason)
	return *sp, nil
}
