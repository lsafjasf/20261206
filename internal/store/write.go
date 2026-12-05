package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/lsafjasf/20261206/internal/model"
)

// SaveBatch persists a batch to its own JSON file and applies the
// relocation results to the annotation index. Pending annotations keep
// their original location and text; relocated ones move and record a
// history entry.
func (s *Store) SaveBatch(b model.Batch) (model.Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if b.ID == "" {
		b.ID = s.nextBatchID(time.Now())
		b.CreatedAt = time.Now().UTC()
	}
	if _, exists := s.batches[b.ID]; exists {
		return model.Batch{}, fmt.Errorf("batch %s already exists", b.ID)
	}

	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return model.Batch{}, fmt.Errorf("marshal batch: %w", err)
	}
	path := filepath.Join(s.batchDir, b.ID+".json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return model.Batch{}, fmt.Errorf("write batch file: %w", err)
	}

	for _, item := range b.Items {
		ann, ok := s.annotations[item.AnnotationID]
		if !ok {
			continue
		}
		ann.Status = item.Status
		ann.Conflict = item.Conflict
		ann.Candidates = item.Candidates
		ann.UpdatedAt = b.CreatedAt
		if item.Status == model.StatusRelocated && item.To != nil {
			ann.Current = *item.To
			ann.History = append(ann.History, model.HistoryEntry{
				VersionID:       item.To.VersionID,
				Page:            item.To.Page,
				ParagraphID:     item.To.ParagraphID,
				ParagraphNumber: item.To.ParagraphNumber,
				At:              b.CreatedAt,
				BatchID:         b.ID,
				Note:            fmt.Sprintf("批次 %s 自动重定位", b.ID),
			})
		}
		s.annotations[item.AnnotationID] = ann
	}
	s.batches[b.ID] = b
	return b, nil
}

// Confirm moves a previously pending annotation to a human-selected
// paragraph and records the confirmation in its history.
func (s *Store) Confirm(c model.Confirmation) (model.Annotation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ann, ok := s.annotations[c.AnnotationID]
	if !ok {
		return model.Annotation{}, fmt.Errorf("annotation %s not found", c.AnnotationID)
	}
	if ann.Status != model.StatusPending {
		return model.Annotation{}, fmt.Errorf("annotation %s is not pending confirmation", c.AnnotationID)
	}
	para, page, ok := s.findParagraphLocked(c.VersionID, c.ParagraphID)
	if !ok {
		return model.Annotation{}, fmt.Errorf("paragraph %s in %s not found", c.ParagraphID, c.VersionID)
	}

	now := time.Now().UTC()
	ann.Current = model.Location{
		VersionID:       c.VersionID,
		Page:            page,
		ParagraphID:     para.ID,
		ParagraphNumber: para.Number,
	}
	ann.Status = model.StatusRelocated
	ann.Conflict = false
	ann.Candidates = nil
	ann.UpdatedAt = now
	ann.History = append(ann.History, model.HistoryEntry{
		VersionID:       c.VersionID,
		Page:            page,
		ParagraphID:     para.ID,
		ParagraphNumber: para.Number,
		At:              now,
		BatchID:         "",
		Note:            fmt.Sprintf("由 %s 人工确认", c.Handler),
	})
	s.annotations[ann.ID] = ann
	return ann, nil
}

func (s *Store) findParagraphLocked(versionID, paragraphID string) (model.Paragraph, int, bool) {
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
