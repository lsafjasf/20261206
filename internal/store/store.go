// Package store persists mapping versions, audits and query records as
// versioned JSON files. Writes are atomic (temp file + rename).
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"termsvc/internal/domain"
)

var ErrNotFound = errors.New("record not found")

// Store is a file-backed JSON store safe for concurrent use.
type Store struct {
	root string
	mu   sync.RWMutex
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) Root() string { return s.root }

func (s *Store) ensureDirs() error {
	for _, d := range []string{"mappings", "archives", "data/regional"} {
		if err := os.MkdirAll(filepath.Join(s.root, d), 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", d, err)
		}
	}
	return nil
}

func key(languagePair, dom string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_")
	return safe.Replace(languagePair) + "__" + safe.Replace(dom)
}

func (s *Store) mappingPath(languagePair, dom string) string {
	return filepath.Join(s.root, "mappings", key(languagePair, dom)+".json")
}

func (s *Store) archivePath(languagePair, dom string, version int) string {
	return filepath.Join(s.root, "archives", key(languagePair, dom), fmt.Sprintf("v%d.json", version))
}

// ArchivePath returns the on-disk path used for a version archive.
func (s *Store) ArchivePath(languagePair, dom string, version int) string {
	return s.archivePath(languagePair, dom, version)
}

// LoadMapping returns the mapping state for a language pair + domain.
func (s *Store) LoadMapping(languagePair, dom string) (*domain.MappingState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var state domain.MappingState
	if err := readJSON(s.mappingPath(languagePair, dom), &state); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("mapping %s/%s: %w", languagePair, dom, ErrNotFound)
		}
		return nil, err
	}
	return &state, nil
}

// ListMappings returns all stored mapping states.
func (s *Store) ListMappings() ([]domain.MappingState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dir := filepath.Join(s.root, "mappings")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []domain.MappingState
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		var state domain.MappingState
		if err := readJSON(filepath.Join(dir, e.Name()), &state); err != nil {
			return nil, err
		}
		out = append(out, state)
	}
	return out, nil
}

// SaveMapping persists a mapping state.
func (s *Store) SaveMapping(state *domain.MappingState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDirs(); err != nil {
		return err
	}
	return writeJSON(s.mappingPath(state.LanguagePair, state.Domain), state)
}

// SaveArchive writes a per-version archive and returns its file path.
func (s *Store) SaveArchive(a *domain.VersionArchive) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDirs(); err != nil {
		return "", err
	}
	p := s.archivePath(a.LanguagePair, a.Domain, a.Version)
	if err := writeJSON(p, a); err != nil {
		return "", err
	}
	if a.RollbackPoint != nil && a.RollbackPoint.ArchiveFile == "" {
		a.RollbackPoint.ArchiveFile = p
	}
	return p, nil
}

// LoadArchive reads a specific version archive.
func (s *Store) LoadArchive(languagePair, dom string, version int) (*domain.VersionArchive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var a domain.VersionArchive
	if err := readJSON(s.archivePath(languagePair, dom, version), &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// ListArchiveVersions returns archived version numbers in ascending order.
func (s *Store) ListArchiveVersions(languagePair, dom string) ([]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dir := filepath.Join(s.root, "archives", key(languagePair, dom))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var versions []int
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".json")
		var v int
		if _, err := fmt.Sscanf(name, "v%d", &v); err == nil {
			versions = append(versions, v)
		}
	}
	// sort via simple insertion to avoid extra import noise in callers
	for i := 1; i < len(versions); i++ {
		for j := i; j > 0 && versions[j-1] > versions[j]; j-- {
			versions[j-1], versions[j] = versions[j], versions[j-1]
		}
	}
	return versions, nil
}

func (s *Store) loadSlice(path string, v any) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return readJSON(path, v)
}

func (s *Store) saveSlice(path string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDirs(); err != nil {
		return err
	}
	return writeJSON(path, v)
}

func (s *Store) auditsPath() string  { return filepath.Join(s.root, "audits.json") }
func (s *Store) queriesPath() string { return filepath.Join(s.root, "queries.json") }
func (s *Store) paragraphsPath() string {
	return filepath.Join(s.root, "paragraphs.json")
}

func (s *Store) LoadAudits() ([]domain.AuditEntry, error) {
	var out []domain.AuditEntry
	err := s.loadSlice(s.auditsPath(), &out)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return out, err
}

func (s *Store) SaveAudits(a []domain.AuditEntry) error {
	return s.saveSlice(s.auditsPath(), a)
}

func (s *Store) LoadQueries() ([]domain.RegisteredQuery, error) {
	var out []domain.RegisteredQuery
	err := s.loadSlice(s.queriesPath(), &out)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return out, err
}

func (s *Store) SaveQueries(q []domain.RegisteredQuery) error {
	return s.saveSlice(s.queriesPath(), q)
}

func (s *Store) LoadParagraphs() ([]domain.Paragraph, error) {
	var out []domain.Paragraph
	err := s.loadSlice(s.paragraphsPath(), &out)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return out, err
}

func (s *Store) SaveParagraphs(p []domain.Paragraph) error {
	return s.saveSlice(s.paragraphsPath(), p)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
