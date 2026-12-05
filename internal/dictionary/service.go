// Package dictionary implements the versioned, auditable terminology
// mapping service. Mappings are keyed by language pair and domain; every
// committed change produces a JSON version archive.
package dictionary

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"termsvc/internal/domain"
	"termsvc/internal/recall"
	"termsvc/internal/store"
)

// ConfidenceThreshold below this value submissions are quarantined and may
// not be merged into the mapping directly.
const ConfidenceThreshold = 0.6

var (
	ErrMappingNotFound = errors.New("mapping not found")
	ErrTermNotFound    = errors.New("term not found")
	ErrLowConfidence   = errors.New("low-confidence mapping cannot be merged directly")
	ErrAlreadyLocked   = errors.New("term is already locked")
	ErrNoCandidates    = errors.New("term has no candidates")
)

// Service coordinates storage, conflict detection, approval and recall.
type Service struct {
	mu       sync.Mutex
	store    *store.Store
	registry *recall.Registry
}

func NewService(st *store.Store, registry *recall.Registry) *Service {
	return &Service{store: st, registry: registry}
}

// InitMapping creates an empty mapping if it does not exist yet.
func (s *Service) InitMapping(languagePair, dom string) (*domain.MappingState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if state, err := s.store.LoadMapping(languagePair, dom); err == nil {
		return state, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	state := &domain.MappingState{
		LanguagePair: languagePair,
		Domain:       dom,
		Terms:        []domain.Term{},
		Quarantined:  []domain.Term{},
		UpdatedAt:    time.Now().UTC(),
	}
	if err := s.store.SaveMapping(state); err != nil {
		return nil, err
	}
	archive := &domain.VersionArchive{
		LanguagePair: languagePair,
		Domain:       dom,
		Version:      0,
		CreatedAt:    state.UpdatedAt,
		Trigger:      "baseline",
		Terms:        []domain.Term{},
		Conflicts:    []domain.Conflict{},
	}
	if _, err := s.store.SaveArchive(archive); err != nil {
		return nil, err
	}
	return state, nil
}

// GetMapping loads a mapping or returns ErrMappingNotFound.
func (s *Service) GetMapping(languagePair, dom string) (*domain.MappingState, error) {
	state, err := s.store.LoadMapping(languagePair, dom)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s/%s", ErrMappingNotFound, languagePair, dom)
		}
		return nil, err
	}
	return state, nil
}

// ListMappings returns every mapping state.
func (s *Service) ListMappings() ([]domain.MappingState, error) {
	return s.store.ListMappings()
}

func newTermID(state *domain.MappingState) string {
	return fmt.Sprintf("t-%s-%s-%d",
		sanitize(state.LanguagePair), sanitize(state.Domain), len(state.Terms)+len(state.Quarantined)+1)
}

func sanitize(v string) string {
	v = strings.ToLower(v)
	repl := strings.NewReplacer("/", "-", "\\", "-", ":", "-", " ", "-", "_", "-")
	return repl.Replace(v)
}

func (s *Service) appendAudit(entry domain.AuditEntry) error {
	audits, err := s.store.LoadAudits()
	if err != nil {
		return err
	}
	entry.Time = time.Now().UTC()
	entry.ID = fmt.Sprintf("audit-%d", len(audits)+1)
	audits = append(audits, entry)
	return s.store.SaveAudits(audits)
}

// AuditTrail returns the full audit log.
func (s *Service) AuditTrail() ([]domain.AuditEntry, error) {
	return s.store.LoadAudits()
}
