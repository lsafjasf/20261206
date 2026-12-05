// Package service orchestrates mock questions, immutable snapshots, rewrite
// validation, per-source recall and the JSON archive.
package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"rewriteguard/internal/archive"
	"rewriteguard/internal/domain"
	"rewriteguard/internal/mock"
	"rewriteguard/internal/recall"
	"rewriteguard/internal/rewrite"
	"rewriteguard/internal/store"
)

var (
	ErrNotFound       = errors.New("record not found")
	ErrInvalidRequest = errors.New("invalid request")
	ErrConflict       = errors.New("conflict")
)

// StoppedError is returned when any rewrite lost a negation condition. The
// invalidations are carried to the caller and the JSON archive; no recall is
// executed for this snapshot.
type StoppedError struct {
	SnapshotID    string
	Invalidations []domain.Invalidation
}

func (e *StoppedError) Error() string {
	if len(e.Invalidations) == 0 {
		return fmt.Sprintf("snapshot %s execution stopped before recall", e.SnapshotID)
	}
	return fmt.Sprintf("snapshot %s execution stopped before recall: %s", e.SnapshotID, e.Invalidations[0].Reason)
}

func (e *StoppedError) Is(target error) bool { return target == ErrConflict }

// ValidationError means a record failed structural checks and was not
// archived.
type ValidationError struct {
	Errors []string
}

func (e *ValidationError) Error() string {
	return "validation failed: " + strings.Join(e.Errors, "; ")
}

func (e *ValidationError) Is(target error) bool { return target == ErrInvalidRequest }

// Options inject test clocks and ids while keeping production defaults local.
type Options struct {
	DataDir string
	Clock   func() time.Time
	ID      func(prefix string) string
}

// Service is safe for concurrent HTTP handlers.
type Service struct {
	mu     sync.Mutex
	mock   *mock.Provider
	store  *store.Store
	gen    *rewrite.Generator
	guard  *rewrite.Guard
	recall *recall.Engine
	clock  func() time.Time
	newID  func(prefix string) string
}

// New creates the service and its data directory.
func New(opts Options) (*Service, error) {
	st, err := store.New(opts.DataDir)
	if err != nil {
		return nil, err
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	id := opts.ID
	if id == nil {
		id = randomID
	}
	return &Service{
		mock:   mock.NewProvider(),
		store:  st,
		gen:    rewrite.NewGenerator(),
		guard:  rewrite.NewGuard(),
		recall: recall.NewEngine(),
		clock:  clock,
		newID:  id,
	}, nil
}

// MockQueries returns the local ambiguous question set.
func (s *Service) MockQueries() []mock.AmbiguousQuery {
	return s.mock.Queries()
}

// MockQuery returns one local ambiguous question.
func (s *Service) MockQuery(id string) (mock.AmbiguousQuery, error) {
	q, err := s.mock.Query(id)
	if errors.Is(err, mock.ErrNotFound) {
		return mock.AmbiguousQuery{}, fmt.Errorf("%w: mock question %s", ErrNotFound, id)
	}
	return q, err
}

// CreateSnapshot builds an immutable snapshot from a local mock question,
// generates versioned rewrites, validates every filter/negation and archives
// the record before returning it.
func (s *Service) CreateSnapshot(mockID string) (domain.SnapshotRecord, error) {
	mockID = strings.TrimSpace(mockID)
	if mockID == "" {
		return domain.SnapshotRecord{}, fmt.Errorf("%w: mock_id is required", ErrInvalidRequest)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	q, err := s.mock.Query(mockID)
	if errors.Is(err, mock.ErrNotFound) {
		return domain.SnapshotRecord{}, fmt.Errorf("%w: mock question %s", ErrNotFound, mockID)
	}
	if err != nil {
		return domain.SnapshotRecord{}, err
	}
	now := s.clock().UTC()
	original := q.Original()
	snapshot := domain.QuerySnapshot{
		ID:        s.newID("snap"),
		Digest:    domain.ComputeSnapshotDigest(original),
		Original:  original,
		CreatedAt: now,
	}
	variants := s.gen.Generate(snapshot, q, now)
	result := s.guard.Validate(snapshot, variants, now)
	if !result.Validation.Validated {
		return domain.SnapshotRecord{}, &ValidationError{Errors: result.Validation.Errors}
	}
	record := domain.SnapshotRecord{
		Snapshot:   snapshot,
		Rewrites:   variants,
		Status:     result.Status,
		Validation: result.Validation,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.store.SaveSnapshot(record); err != nil {
		return domain.SnapshotRecord{}, err
	}
	if err := s.archiveSnapshot(record, true); err != nil {
		return domain.SnapshotRecord{}, err
	}
	return record, nil
}

// Snapshot returns one snapshot with its original, rewrites, invalidation
// reasons and validation checks.
func (s *Service) Snapshot(id string) (domain.SnapshotRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadSnapshot(id)
}

// Snapshots lists all snapshots in file order.
func (s *Service) Snapshots() ([]domain.SnapshotRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.store.ListSnapshots()
	if err != nil {
		return nil, err
	}
	return records, nil
}

// Archive returns the validated archive document.
func (s *Service) Archive() (domain.ArchiveDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.LoadArchive()
}

// VerifyArchive re-reads the archive from disk and cross-checks versions,
// selections and invalidation reasons.
func (s *Service) VerifyArchive() (domain.ArchiveVerification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.store.LoadArchive()
	if err != nil {
		return domain.ArchiveVerification{}, err
	}
	return archive.Validate(doc), nil
}

func (s *Service) loadSnapshot(id string) (domain.SnapshotRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.SnapshotRecord{}, fmt.Errorf("%w: snapshot id is required", ErrInvalidRequest)
	}
	record, err := s.store.LoadSnapshot(id)
	if errors.Is(err, store.ErrNotFound) {
		return domain.SnapshotRecord{}, fmt.Errorf("%w: snapshot %s", ErrNotFound, id)
	}
	return record, err
}

func (s *Service) archiveSnapshot(record domain.SnapshotRecord, insert bool) error {
	doc, err := s.store.LoadArchive()
	if err != nil {
		return err
	}
	now := s.clock().UTC()
	archiveRecord := domain.ArchiveRecord{
		RecordID:         s.newID("arc"),
		SnapshotID:       record.Snapshot.ID,
		SnapshotDigest:   record.Snapshot.Digest,
		QueryFingerprint: domain.Normalize(record.Snapshot.Original.Text),
		Original:         record.Snapshot.Original,
		Rewrites:         record.Rewrites,
		Status:           record.Status,
		ArchivedAt:       now,
		Validation:       record.Validation,
	}
	replaced := false
	for i := range doc.RewriteRecords {
		if doc.RewriteRecords[i].SnapshotID != record.Snapshot.ID {
			continue
		}
		archiveRecord.RecordID = doc.RewriteRecords[i].RecordID
		archiveRecord.ArchivedAt = doc.RewriteRecords[i].ArchivedAt
		doc.RewriteRecords[i] = archiveRecord
		replaced = true
		break
	}
	if !replaced {
		if !insert {
			return fmt.Errorf("%w: archive record for snapshot %s is missing", ErrConflict, record.Snapshot.ID)
		}
		doc.RewriteRecords = append(doc.RewriteRecords, archiveRecord)
	}
	doc.SchemaVersion = "1"
	doc.UpdatedAt = now
	doc.Invalidations = rebuildInvalidations(doc.RewriteRecords)
	verification := archive.Validate(doc)
	if !verification.Valid {
		return &ValidationError{Errors: verification.Errors}
	}
	return s.store.SaveArchive(doc)
}

func rebuildInvalidations(records []domain.ArchiveRecord) []domain.Invalidation {
	out := make([]domain.Invalidation, 0)
	seen := make(map[string]struct{})
	for _, rec := range records {
		for _, rw := range rec.Rewrites {
			if rw.Invalidation == nil {
				continue
			}
			key := rw.Invalidation.SnapshotID + "|" + rw.Invalidation.RewriteID + "|" + rw.Invalidation.Code
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, *rw.Invalidation)
		}
	}
	return out
}

func randomID(prefix string) string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(buf[:])
}
