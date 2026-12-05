// Package store provides JSON-file persistence for the boundary-sample
// service, including the per-version archive of generation rationale
// and rejection reasons.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"boundarysvc/internal/model"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrMissingSource = errors.New("evidence source is required: provenance cannot be fabricated")
	ErrBadStage      = errors.New("candidate is not in a reviewable stage")
)

// HashContent returns the dedup key for a piece of content.
func HashContent(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type state struct {
	Version    int                          `json:"version"`
	Seq        int                          `json:"seq"`
	Patterns   map[string]model.FailurePattern `json:"patterns"`
	Evidence   map[string]model.Evidence    `json:"evidence"`
	Variants   map[string]model.Variant     `json:"variants"`
	Candidates map[string]model.Candidate   `json:"candidates"`
}

// Store is a mutex-guarded JSON-file store.
type Store struct {
	mu   sync.Mutex
	dir  string
	st   state
}

// Open loads (or initializes) the store rooted at dir.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir}
	s.st = state{
		Version:    1,
		Patterns:   map[string]model.FailurePattern{},
		Evidence:   map[string]model.Evidence{},
		Variants:   map[string]model.Variant{},
		Candidates: map[string]model.Candidate{},
	}
	path := filepath.Join(dir, "store.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.saveLocked()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.st); err != nil {
		return nil, fmt.Errorf("load store: %w", err)
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Join(s.dir, "archive"), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "store.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "store.json"))
}

func (s *Store) nextIDLocked(prefix string) string {
	s.st.Seq++
	return fmt.Sprintf("%s-%06d", prefix, s.st.Seq)
}

// Version returns the current dataset version.
func (s *Store) Version() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Version
}

// AddPattern registers a failure pattern.
func (s *Store) AddPattern(name, description string) (model.FailurePattern, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := model.FailurePattern{
		ID:          s.nextIDLocked("pat"),
		Name:        name,
		Description: description,
		CreatedAt:   time.Now().UTC(),
	}
	s.st.Patterns[p.ID] = p
	return p, s.saveLocked()
}

// AddEvidence registers a real input for a pattern. Source is required.
func (s *Store) AddEvidence(patternID, input, source string) (model.Evidence, error) {
	if source == "" {
		return model.Evidence{}, ErrMissingSource
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Patterns[patternID]; !ok {
		return model.Evidence{}, fmt.Errorf("pattern %s: %w", patternID, ErrNotFound)
	}
	e := model.Evidence{
		ID:        s.nextIDLocked("ev"),
		PatternID: patternID,
		Input:     input,
		Source:    source,
		Hash:      HashContent(input),
		CreatedAt: time.Now().UTC(),
	}
	s.st.Evidence[e.ID] = e
	return e, s.saveLocked()
}

// GetEvidence returns one evidence item (used by the mock to verify
// current state before perturbing).
func (s *Store) GetEvidence(id string) (model.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.st.Evidence[id]
	if !ok {
		return model.Evidence{}, ErrNotFound
	}
	return e, nil
}

// AddVariant records a perturbation of an evidence item, assigning the
// next per-evidence variant version.
func (s *Store) AddVariant(evidenceID, content, generator, rationale string) (model.Variant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Evidence[evidenceID]; !ok {
		return model.Variant{}, fmt.Errorf("evidence %s: %w", evidenceID, ErrNotFound)
	}
	version := 1
	for _, v := range s.st.Variants {
		if v.EvidenceID == evidenceID && v.Version >= version {
			version = v.Version + 1
		}
	}
	v := model.Variant{
		ID:         s.nextIDLocked("var"),
		EvidenceID: evidenceID,
		Version:    version,
		Content:    content,
		Hash:       HashContent(content),
		Generator:  generator,
		Rationale:  rationale,
		CreatedAt:  time.Now().UTC(),
	}
	s.st.Variants[v.ID] = v
	return v, s.saveLocked()
}
