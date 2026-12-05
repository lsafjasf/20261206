package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"factcheck/internal/domain"
)

// Adjudication is a human verdict. Human decisions are the only authoritative
// outputs; model answers are stored separately as candidates.
type Adjudication struct {
	ID               string    `json:"id"`
	ClaimID          string    `json:"claimId"`
	SentenceID       string    `json:"sentenceId"`
	Verdict          string    `json:"verdict"`
	Rationale        string    `json:"rationale"`
	Reviewer         string    `json:"reviewer"`
	DecidedAt        time.Time `json:"decidedAt"`
	QueryAsOf        time.Time `json:"queryAsOf"`
	QueryRegion      string    `json:"queryRegion"`
	RetainedConflict bool      `json:"retainedConflict"`
	Status           string    `json:"status"`
	ArchivedAt       time.Time `json:"archivedAt,omitempty"`
}

// ModelCandidate is a generated draft that never becomes a verdict by itself.
type ModelCandidate struct {
	ID          string    `json:"id"`
	ClaimID     string    `json:"claimId"`
	SentenceID  string    `json:"sentenceId"`
	Model       string    `json:"model"`
	Suggested   string    `json:"suggestedVerdict"`
	Rationale   string    `json:"rationale"`
	GeneratedAt time.Time `json:"generatedAt"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
}

type adjudicationFile struct {
	Adjudications []Adjudication `json:"adjudications"`
}

type candidateFile struct {
	Candidates []ModelCandidate `json:"candidates"`
}

// Store holds the immutable mock dataset plus append-only JSON outputs.
type Store struct {
	mu               sync.RWMutex
	dataPath         string
	adjudicationPath string
	candidatePath    string
	dataset          *domain.Dataset
	adjudications    []Adjudication
	candidates       []ModelCandidate
	now              func() time.Time
}

func New(dataDir, outDir string) (*Store, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}
	s := &Store{
		dataPath:         filepath.Join(dataDir, "mock.json"),
		adjudicationPath: filepath.Join(outDir, "adjudications.json"),
		candidatePath:    filepath.Join(outDir, "model_candidates.json"),
		now:              time.Now,
	}
	if err := s.loadDataset(); err != nil {
		return nil, err
	}
	if err := s.loadAdjudications(); err != nil {
		return nil, err
	}
	if err := s.loadCandidates(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadDataset() error {
	raw, err := os.ReadFile(s.dataPath)
	if err != nil {
		return fmt.Errorf("read mock dataset: %w", err)
	}
	var ds domain.Dataset
	if err := json.Unmarshal(raw, &ds); err != nil {
		return fmt.Errorf("parse mock dataset: %w", err)
	}
	s.dataset = &ds
	return nil
}

func (s *Store) loadAdjudications() error {
	raw, err := os.ReadFile(s.adjudicationPath)
	if errors.Is(err, os.ErrNotExist) {
		s.adjudications = []Adjudication{}
		return nil
	}
	if err != nil {
		return err
	}
	var f adjudicationFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse adjudications: %w", err)
	}
	s.adjudications = f.Adjudications
	return nil
}

func (s *Store) loadCandidates() error {
	raw, err := os.ReadFile(s.candidatePath)
	if errors.Is(err, os.ErrNotExist) {
		s.candidates = []ModelCandidate{}
		return nil
	}
	if err != nil {
		return err
	}
	var f candidateFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse candidates: %w", err)
	}
	s.candidates = f.Candidates
	return nil
}

func (s *Store) Dataset() *domain.Dataset {
	return s.dataset
}

// AddAdjudication archives prior active verdicts for the same sentence while
// retaining every record, then appends the new human decision.
func (s *Store) AddAdjudication(in Adjudication) (Adjudication, error) {
	if strings.TrimSpace(in.SentenceID) == "" {
		return Adjudication{}, errors.New("sentenceId is required")
	}
	if strings.TrimSpace(in.Verdict) == "" {
		return Adjudication{}, errors.New("verdict is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	for i := range s.adjudications {
		if s.adjudications[i].SentenceID == in.SentenceID &&
			s.adjudications[i].Status == "active" {
			s.adjudications[i].Status = "archived"
			s.adjudications[i].ArchivedAt = now
		}
	}
	in.ID = fmt.Sprintf("ADJ-%d", len(s.adjudications)+1)
	in.DecidedAt = now
	in.Status = "active"
	s.adjudications = append(s.adjudications, in)
	if err := atomicWriteJSON(s.adjudicationPath, adjudicationFile{Adjudications: s.adjudications}); err != nil {
		return Adjudication{}, err
	}
	return in, nil
}

func (s *Store) AddCandidate(in ModelCandidate) (ModelCandidate, error) {
	if strings.TrimSpace(in.SentenceID) == "" {
		return ModelCandidate{}, errors.New("sentenceId is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	in.ID = fmt.Sprintf("CAND-%d", len(s.candidates)+1)
	in.GeneratedAt = s.now().UTC()
	in.Kind = "model_candidate"
	in.Status = "candidate"
	s.candidates = append(s.candidates, in)
	if err := atomicWriteJSON(s.candidatePath, candidateFile{Candidates: s.candidates}); err != nil {
		return ModelCandidate{}, err
	}
	return in, nil
}

func (s *Store) Adjudications() []Adjudication {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Adjudication, len(s.adjudications))
	copy(out, s.adjudications)
	return out
}

func (s *Store) Candidates() []ModelCandidate {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ModelCandidate, len(s.candidates))
	copy(out, s.candidates)
	return out
}

func atomicWriteJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
