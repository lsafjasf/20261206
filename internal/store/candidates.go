package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"boundarysvc/internal/model"
)

// AddCandidate composes a candidate from pattern + evidence + variant.
// Duplicate content is merged into the existing candidate first; the
// returned bool reports whether a new candidate was created. A
// generation-rationale archive entry is written under the current
// dataset version.
func (s *Store) AddCandidate(patternID, evidenceID, variantID, rationale string) (model.Candidate, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Patterns[patternID]; !ok {
		return model.Candidate{}, false, fmt.Errorf("pattern %s: %w", patternID, ErrNotFound)
	}
	e, ok := s.st.Evidence[evidenceID]
	if !ok {
		return model.Candidate{}, false, fmt.Errorf("evidence %s: %w", evidenceID, ErrNotFound)
	}
	v, ok := s.st.Variants[variantID]
	if !ok {
		return model.Candidate{}, false, fmt.Errorf("variant %s: %w", variantID, ErrNotFound)
	}
	if v.EvidenceID != e.ID {
		return model.Candidate{}, false, fmt.Errorf("variant %s does not derive from evidence %s", variantID, evidenceID)
	}
	hash := HashContent(v.Content)
	for id, c := range s.st.Candidates {
		if c.Hash == hash {
			c.MergedFrom = append(c.MergedFrom, variantID)
			s.st.Candidates[id] = c
			return c, false, s.saveLocked()
		}
	}
	c := model.Candidate{
		ID:             s.nextIDLocked("cand"),
		PatternID:      patternID,
		EvidenceID:     evidenceID,
		VariantID:      variantID,
		VariantVersion: v.Version,
		Content:        v.Content,
		Hash:           hash,
		Stage:          model.StagePending,
		CreatedAt:      time.Now().UTC(),
	}
	s.st.Candidates[c.ID] = c
	if err := s.appendArchiveLocked(model.ArchiveEntry{
		Kind:        "generation",
		CandidateID: c.ID,
		EvidenceID:  evidenceID,
		Rationale:   rationale,
	}); err != nil {
		return model.Candidate{}, false, err
	}
	return c, true, s.saveLocked()
}

// ListCandidates returns candidates, optionally filtered by stage,
// ordered by ID for stable item-by-item review.
func (s *Store) ListCandidates(stage model.Stage) []model.Candidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []model.Candidate{}
	for _, c := range s.st.Candidates {
		if stage == "" || c.Stage == stage {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Submit moves a draft candidate into the review queue.
func (s *Store) Submit(id string) (model.Candidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.st.Candidates[id]
	if !ok {
		return model.Candidate{}, ErrNotFound
	}
	if c.Stage != model.StageDraft {
		return model.Candidate{}, ErrBadStage
	}
	c.Stage = model.StagePending
	s.st.Candidates[id] = c
	return c, s.saveLocked()
}

// Review applies a per-item accept/reject decision. Rejections require
// a reason and are archived under the current dataset version; accepts
// bump the dataset version so the archive stays version-aligned.
func (s *Store) Review(id, action, reason, reviewer string) (model.Candidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.st.Candidates[id]
	if !ok {
		return model.Candidate{}, ErrNotFound
	}
	if !c.Stage.CanReview() {
		return model.Candidate{}, ErrBadStage
	}
	switch action {
	case "accept":
		c.Stage = model.StageAccepted
	case "reject":
		if reason == "" {
			return model.Candidate{}, fmt.Errorf("rejection reason is required")
		}
		c.Stage = model.StageRejected
	default:
		return model.Candidate{}, fmt.Errorf("unknown action %q", action)
	}
	c.Review = &model.Review{
		Action:    action,
		Reason:    reason,
		Reviewer:  reviewer,
		DecidedAt: time.Now().UTC(),
	}
	s.st.Candidates[id] = c
	if action == "reject" {
		if err := s.appendArchiveLocked(model.ArchiveEntry{
			Kind:        "rejection",
			CandidateID: c.ID,
			EvidenceID:  c.EvidenceID,
			Reason:      reason,
		}); err != nil {
			return model.Candidate{}, err
		}
	} else {
		s.st.Version++
	}
	return c, s.saveLocked()
}

// appendArchiveLocked records an entry in the current version's JSON
// archive file (data/archive/v<version>.json).
func (s *Store) appendArchiveLocked(entry model.ArchiveEntry) error {
	entry.Version = s.st.Version
	entry.RecordedAt = time.Now().UTC()
	path := filepath.Join(s.dir, "archive", fmt.Sprintf("v%d.json", entry.Version))
	entries := []model.ArchiveEntry{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &entries); err != nil {
			return fmt.Errorf("load archive %s: %w", path, err)
		}
	}
	entries = append(entries, entry)
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Archive returns the archived entries for one dataset version.
func (s *Store) Archive(version int) ([]model.ArchiveEntry, error) {
	path := filepath.Join(s.dir, "archive", fmt.Sprintf("v%d.json", version))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrNotFound
	}
	var entries []model.ArchiveEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
