package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"toolplan/internal/domain"
)

type Store struct {
	root     string
	mu       sync.Mutex
	audit    []domain.AuditRecord
	failures []domain.FailureRecord
}

type auditFile struct {
	Version int                  `json:"version"`
	Records []domain.AuditRecord `json:"records"`
}

type failureFile struct {
	Version int                    `json:"version"`
	Records []domain.FailureRecord `json:"records"`
}

func Open(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(filepath.Join(root, "plans"), 0o750); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	s := &Store{root: root}
	if err := s.loadAudit(); err != nil {
		return nil, err
	}
	if err := s.loadFailures(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Root() string {
	return s.root
}

func (s *Store) AuditPath() string {
	return filepath.Join(s.root, "audit.json")
}

func (s *Store) FailuresPath() string {
	return filepath.Join(s.root, "failures.json")
}

func (s *Store) PlanPath(planID string) string {
	return filepath.Join(s.root, "plans", planID+".json")
}

func (s *Store) SavePlan(plan *domain.Plan) error {
	if plan == nil {
		return errors.New("plan is nil")
	}
	if !validID(plan.ID) {
		return fmt.Errorf("invalid plan id %q", plan.ID)
	}

	hash, err := replayHash(plan)
	if err != nil {
		return err
	}
	plan.ReplaySHA256 = hash
	plan.PlanFile = s.PlanPath(plan.ID)
	plan.AuditFile = s.AuditPath()
	plan.FailuresFile = s.FailuresPath()

	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("encode plan: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return atomicWrite(plan.PlanFile, raw)
}

func (s *Store) LoadPlan(planID string) (*domain.Plan, error) {
	if !validID(planID) {
		return nil, fmt.Errorf("invalid plan id %q", planID)
	}
	raw, err := os.ReadFile(s.PlanPath(planID))
	if err != nil {
		return nil, err
	}
	var plan domain.Plan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, fmt.Errorf("decode plan %s: %w", planID, err)
	}
	return &plan, nil
}

func (s *Store) AppendAudit(record domain.AuditRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, record)
	raw, err := json.MarshalIndent(auditFile{Version: 1, Records: s.audit}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode audit: %w", err)
	}
	return atomicWrite(s.AuditPath(), raw)
}

func (s *Store) Audit() []domain.AuditRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.AuditRecord(nil), s.audit...)
}

func (s *Store) AppendFailure(record domain.FailureRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = append(s.failures, record)
	raw, err := json.MarshalIndent(failureFile{Version: 1, Records: s.failures}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode failures: %w", err)
	}
	return atomicWrite(s.FailuresPath(), raw)
}

func (s *Store) Failures() []domain.FailureRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.FailureRecord(nil), s.failures...)
}

func (s *Store) loadAudit() error {
	raw, err := os.ReadFile(s.AuditPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read audit: %w", err)
	}
	var file auditFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("decode audit: %w", err)
	}
	s.audit = file.Records
	return nil
}

func (s *Store) loadFailures() error {
	raw, err := os.ReadFile(s.FailuresPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read failures: %w", err)
	}
	var file failureFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("decode failures: %w", err)
	}
	s.failures = file.Records
	return nil
}

func replayHash(plan *domain.Plan) (string, error) {
	copy := *plan
	copy.ReplaySHA256 = ""
	copy.PlanFile = ""
	copy.AuditFile = ""
	copy.FailuresFile = ""
	raw, err := json.Marshal(copy)
	if err != nil {
		return "", fmt.Errorf("encode replay view: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func validID(id string) bool {
	if id == "" || len(id) > 128 || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func atomicWrite(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
