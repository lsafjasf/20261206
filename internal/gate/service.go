// Package gate runs prompt-version shadow comparisons and produces immutable
// receipts. It never promotes a shadow prompt over historical reviews.
package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"reviewgate/internal/mock"
	"reviewgate/internal/model"
)

var (
	// ErrVersionNotFound is returned for an unknown prompt version.
	ErrVersionNotFound = errors.New("prompt version not found")
	// ErrCandidateNotShadow is returned when a non-shadow candidate is run.
	ErrCandidateNotShadow = errors.New("candidate prompt must remain in shadow status")
	// ErrBaseNotHistorical is returned when the comparison base is itself a
	// shadow candidate.
	ErrBaseNotHistorical = errors.New("base prompt must be the historical authority")
	// ErrSameVersion is returned when base and candidate are identical.
	ErrSameVersion = errors.New("base and candidate versions must differ")
	// ErrShadowOnly prevents a shadow prompt from replacing history.
	ErrShadowOnly = errors.New("shadow prompt cannot replace historical reviews")
	// ErrAlreadyActive is returned when the requested prompt is already active.
	ErrAlreadyActive = errors.New("prompt version is already active")
	// ErrArchivedVersion is returned when an archived prompt is activated.
	ErrArchivedVersion = errors.New("archived prompt version cannot be activated")
)

// Config wires the service to deterministic data and a clock.
type Config struct {
	Rubric      model.Rubric
	Calibration model.Calibration
	Versions    []model.PromptVersion
	Samples     []model.Sample
	Evaluator   mock.Evaluator
	Now         func() time.Time
}

// Service is a concurrency-safe in-memory review gate.
type Service struct {
	mu           sync.RWMutex
	rubric       model.Rubric
	calibration  model.Calibration
	versions     map[string]model.PromptVersion
	versionOrder []string
	samples      []model.Sample
	evaluator    mock.Evaluator
	now          func() time.Time

	runs      []model.ShadowRun
	reviews   []model.Review
	rollbacks []model.RollbackPoint
	events    []model.Event
}

// New creates a service. Missing clock or evaluator values use defaults.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	s := &Service{
		rubric:      cfg.Rubric,
		calibration: cfg.Calibration,
		versions:    map[string]model.PromptVersion{},
		samples:     append([]model.Sample(nil), cfg.Samples...),
		evaluator:   cfg.Evaluator,
		now:         cfg.Now,
	}
	if s.evaluator == nil {
		s.evaluator = mock.NewDeterministic()
	}
	for _, version := range cfg.Versions {
		s.AddVersion(version)
	}
	return s
}

// AddVersion inserts a prompt version, replacing a duplicate ID.
func (s *Service) AddVersion(version model.PromptVersion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.versions[version.ID]; !exists {
		s.versionOrder = append(s.versionOrder, version.ID)
	}
	s.versions[version.ID] = cloneVersion(version)
}

// Version returns one prompt version.
func (s *Service) Version(id string) (model.PromptVersion, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, ok := s.versions[id]
	if !ok {
		return model.PromptVersion{}, false
	}
	return cloneVersion(version), true
}

// Versions returns prompt versions in registration order.
func (s *Service) Versions() []model.PromptVersion {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.PromptVersion, 0, len(s.versionOrder))
	for _, id := range s.versionOrder {
		out = append(out, cloneVersion(s.versions[id]))
	}
	return out
}

// Samples returns the configured review samples.
func (s *Service) Samples() []model.Sample {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Sample{}, s.samples...)
}

// Rubric returns the immutable scoring standard.
func (s *Service) Rubric() model.Rubric {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rubric
}

// Calibration returns the current score thresholds.
func (s *Service) Calibration() model.Calibration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.calibration
}

// Runs returns shadow runs in creation order.
func (s *Service) Runs() []model.ShadowRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.ShadowRun{}, s.runs...)
}

// Run returns one shadow run by ID.
func (s *Service) Run(id string) (model.ShadowRun, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, run := range s.runs {
		if run.ID == id {
			return run, true
		}
	}
	return model.ShadowRun{}, false
}

// Reviews returns the open manual-review queue.
func (s *Service) Reviews() []model.Review {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Review{}, s.reviews...)
}

// RollbackPoints returns pre-activation snapshots.
func (s *Service) RollbackPoints() []model.RollbackPoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.RollbackPoint{}, s.rollbacks...)
}

// Events returns append-only audit events.
func (s *Service) Events() []model.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Event{}, s.events...)
}

// Archive builds an archive payload. Access metadata is added by the writer.
func (s *Service) Archive(actor string) model.Archive {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.now()
	calibration := s.calibration
	calibration.UpdatedAt = now
	return model.Archive{
		Schema:         "reviewgate-archive/v1",
		GeneratedAt:    now,
		Access:         model.Access{Actor: actor},
		Rubric:         s.rubric,
		Calibration:    calibration,
		ReviewVersions: s.versionsInOrderLocked(),
		RollbackPoints: append([]model.RollbackPoint{}, s.rollbacks...),
		ShadowRuns:     append([]model.ShadowRun{}, s.runs...),
		Reviews:        append([]model.Review{}, s.reviews...),
	}
}

func (s *Service) versionsInOrderLocked() []model.PromptVersion {
	out := make([]model.PromptVersion, 0, len(s.versionOrder))
	for _, id := range s.versionOrder {
		out = append(out, cloneVersion(s.versions[id]))
	}
	return out
}

func cloneVersion(version model.PromptVersion) model.PromptVersion {
	data, err := json.Marshal(version)
	if err != nil {
		return version
	}
	var out model.PromptVersion
	if err := json.Unmarshal(data, &out); err != nil {
		return version
	}
	return out
}

// Activate always rejects a shadow prompt. The only permitted path from
// shadow to active requires an external review workflow, not a direct swap.
func (s *Service) Activate(id, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versions[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrVersionNotFound, id)
	}
	switch version.Status {
	case model.StatusShadow:
		s.events = append(s.events, model.Event{
			ID: newID("event"), Action: "activation.rejected", Actor: actor, Target: id,
			Detail:    "shadow candidate requires review workflow; historical reviews remain authoritative",
			CreatedAt: s.now(),
		})
		return fmt.Errorf("%w: %s", ErrShadowOnly, id)
	case model.StatusActive:
		return fmt.Errorf("%w: %s", ErrAlreadyActive, id)
	default:
		return fmt.Errorf("%w: %s", ErrArchivedVersion, id)
	}
}
