// Package store holds the in-memory document/annotation index and
// persists every relocation batch as an individual JSON file.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lsafjasf/20261206/internal/model"
)

// Store is safe for concurrent use.
type Store struct {
	mu          sync.RWMutex
	batchDir    string
	document    model.Document
	versions    map[string]model.Version
	annotations map[string]model.Annotation
	batches     map[string]model.Batch
	batchSeq    int
}

// New builds a store seeded with the given mock data and loads any
// batch JSON files already present in batchDir.
func New(batchDir string, doc model.Document, vers []model.Version, anns []model.Annotation) (*Store, error) {
	if err := os.MkdirAll(batchDir, 0o755); err != nil {
		return nil, fmt.Errorf("create batch dir: %w", err)
	}
	s := &Store{
		batchDir:    batchDir,
		document:    doc,
		versions:    make(map[string]model.Version),
		annotations: make(map[string]model.Annotation),
		batches:     make(map[string]model.Batch),
	}
	for _, v := range vers {
		s.versions[v.ID] = v
	}
	for _, a := range anns {
		s.annotations[a.ID] = a
	}
	if err := s.loadBatches(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadBatches() error {
	entries, err := os.ReadDir(s.batchDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.batchDir, e.Name()))
		if err != nil {
			return err
		}
		var b model.Batch
		if err := json.Unmarshal(raw, &b); err != nil {
			return fmt.Errorf("parse %s: %w", e.Name(), err)
		}
		s.batches[b.ID] = b
	}
	return nil
}

// GetDocument returns the document descriptor.
func (s *Store) GetDocument() model.Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.document
}

// GetVersion returns a version by ID.
func (s *Store) GetVersion(id string) (model.Version, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.versions[id]
	return v, ok
}

// ListVersions returns versions ordered by sequence number.
func (s *Store) ListVersions() []model.Version {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Version, 0, len(s.versions))
	for _, v := range s.versions {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// GetAnnotation returns one annotation by ID.
func (s *Store) GetAnnotation(id string) (model.Annotation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.annotations[id]
	return a, ok
}

// ListAnnotations returns all annotations ordered by ID.
func (s *Store) ListAnnotations() []model.Annotation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Annotation, 0, len(s.annotations))
	for _, a := range s.annotations {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// FindParagraph locates a paragraph inside a version.
func (s *Store) FindParagraph(versionID, paragraphID string) (model.Paragraph, int, bool) {
	v, ok := s.versions[versionID]
	if !ok {
		return model.Paragraph{}, 0, false
	}
	for _, p := range v.Pages {
		for _, para := range p.Paragraphs {
			if para.ID == paragraphID {
				return para, p.Number, true
			}
		}
	}
	return model.Paragraph{}, 0, false
}

// GetBatch returns a persisted batch.
func (s *Store) GetBatch(id string) (model.Batch, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.batches[id]
	return b, ok
}

// ListBatches returns batches newest first.
func (s *Store) ListBatches() []model.Batch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Batch, 0, len(s.batches))
	for _, b := range s.batches {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (s *Store) nextBatchID(now time.Time) string {
	s.batchSeq++
	return fmt.Sprintf("batch-%s-%02d", now.UTC().Format("20060102T150405"), s.batchSeq)
}
