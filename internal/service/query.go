package service

import (
	"errors"
	"fmt"
	"strings"

	"rewriteguard/internal/archive"
	"rewriteguard/internal/domain"
	"rewriteguard/internal/recall"
	"rewriteguard/internal/store"
)

// QueryRequest controls the recall sources shown side by side. An empty source
// list means original plus every valid rewrite; an explicit list may select a
// subset of rewrite ids, but the original is always kept alongside them.
type QueryRequest struct {
	Sources []string `json:"sources"`
	Limit   int      `json:"limit"`
}

// Query executes controlled recall and stores the grouped result. The response
// has no merged result array: each original/rewrite source keeps its own
// result list and each item carries source_id.
func (s *Service) Query(snapshotID string, req QueryRequest) (domain.RecallGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.loadSnapshot(snapshotID)
	if err != nil {
		return domain.RecallGroup{}, err
	}
	if record.Status == domain.SnapshotStopped {
		return domain.RecallGroup{}, &StoppedError{
			SnapshotID:    record.Snapshot.ID,
			Invalidations: domain.Invalidations(record.Rewrites),
		}
	}
	if !record.Validation.Validated {
		return domain.RecallGroup{}, &ValidationError{Errors: record.Validation.Errors}
	}
	now := s.clock().UTC()
	group, err := s.recall.Run(record.Snapshot, record.Rewrites, req.Sources, req.Limit, now)
	if err != nil {
		if errors.Is(err, recall.ErrSourceInvalid) {
			return domain.RecallGroup{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
		if errors.Is(err, recall.ErrSourceNotFound) {
			return domain.RecallGroup{}, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		return domain.RecallGroup{}, err
	}
	checks, errs := validateRecallGroup(group, record)
	if len(errs) > 0 {
		return domain.RecallGroup{}, &ValidationError{Errors: errs}
	}
	if err := s.store.SaveRecall(group); err != nil {
		return domain.RecallGroup{}, err
	}
	record.Status = domain.SnapshotCompleted
	record.UpdatedAt = now
	record.Validation.Checks = appendUnique(record.Validation.Checks, checks...)
	if err := s.store.SaveSnapshot(record); err != nil {
		return domain.RecallGroup{}, err
	}
	if err := s.archiveSnapshot(record, false); err != nil {
		return domain.RecallGroup{}, err
	}
	return group, nil
}

// Recall reads a previously executed grouped recall.
func (s *Service) Recall(snapshotID string) (domain.RecallGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	group, err := s.store.LoadRecall(strings.TrimSpace(snapshotID))
	if errors.Is(err, store.ErrNotFound) {
		return domain.RecallGroup{}, fmt.Errorf("%w: recall %s", ErrNotFound, snapshotID)
	}
	return group, err
}

// SelectionRequest is one manual choice of a validated rewrite version.
type SelectionRequest struct {
	RewriteID string `json:"rewrite_id"`
	Operator  string `json:"operator"`
	Rationale string `json:"rationale"`
}

// Select validates a manual rewrite choice and archives it in the same JSON
// document as versions and invalidation reasons.
func (s *Service) Select(snapshotID string, req SelectionRequest) (domain.Selection, domain.ArchiveDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.loadSnapshot(snapshotID)
	if err != nil {
		return domain.Selection{}, domain.ArchiveDocument{}, err
	}
	if record.Status == domain.SnapshotStopped {
		return domain.Selection{}, domain.ArchiveDocument{}, &StoppedError{
			SnapshotID:    record.Snapshot.ID,
			Invalidations: domain.Invalidations(record.Rewrites),
		}
	}
	rewriteID := strings.TrimSpace(req.RewriteID)
	operator := strings.TrimSpace(req.Operator)
	rationale := strings.TrimSpace(req.Rationale)
	if rewriteID == "" || operator == "" || rationale == "" {
		return domain.Selection{}, domain.ArchiveDocument{},
			fmt.Errorf("%w: rewrite_id, operator and rationale are required", ErrInvalidRequest)
	}
	var chosen domain.RewriteVariant
	found := false
	for _, rw := range record.Rewrites {
		if rw.ID == rewriteID {
			chosen, found = rw, true
			break
		}
	}
	if !found {
		return domain.Selection{}, domain.ArchiveDocument{}, fmt.Errorf("%w: rewrite %s", ErrNotFound, rewriteID)
	}
	if chosen.Status != domain.StatusValid || chosen.Invalidation != nil {
		return domain.Selection{}, domain.ArchiveDocument{},
			fmt.Errorf("%w: rewrite %s is invalid and cannot be selected", ErrConflict, rewriteID)
	}
	if chosen.SnapshotID != record.Snapshot.ID || chosen.SnapshotDigest != record.Snapshot.Digest {
		return domain.Selection{}, domain.ArchiveDocument{},
			&ValidationError{Errors: []string{"selected rewrite does not share the query snapshot"}}
	}

	doc, err := s.store.LoadArchive()
	if err != nil {
		return domain.Selection{}, domain.ArchiveDocument{}, err
	}
	for _, existing := range doc.Selections {
		if existing.SnapshotID != record.Snapshot.ID {
			continue
		}
		if existing.ChosenVariantID == rewriteID && existing.Operator == operator && existing.Rationale == rationale {
			return existing, doc, nil
		}
		return domain.Selection{}, domain.ArchiveDocument{},
			fmt.Errorf("%w: snapshot %s already has a manual selection", ErrConflict, record.Snapshot.ID)
	}
	now := s.clock().UTC()
	selection := domain.Selection{
		SelectionID:      s.newID("sel"),
		SnapshotID:       record.Snapshot.ID,
		ChosenVariantID:  chosen.ID,
		ChosenLabel:      chosen.Label,
		Operator:         operator,
		Rationale:        rationale,
		SelectedAt:       now,
		Validated:        true,
		ValidationChecks: []string{"variant_belongs_to_snapshot", "variant_version_valid", "variant_status_valid"},
	}
	doc.Selections = append(doc.Selections, selection)
	doc.SchemaVersion = "1"
	doc.UpdatedAt = now
	doc.Invalidations = rebuildInvalidations(doc.RewriteRecords)
	verification := archive.Validate(doc)
	if !verification.Valid {
		return domain.Selection{}, domain.ArchiveDocument{}, &ValidationError{Errors: verification.Errors}
	}
	if err := s.store.SaveArchive(doc); err != nil {
		return domain.Selection{}, domain.ArchiveDocument{}, err
	}
	return selection, doc, nil
}

func validateRecallGroup(group domain.RecallGroup, record domain.SnapshotRecord) ([]string, []string) {
	var errs []string
	checks := []string{"query_results_kept_per_source", "original_and_rewrites_share_snapshot"}
	if group.MergeMode != "per_source" {
		errs = append(errs, "recall merge_mode must be per_source")
	}
	if group.SnapshotID != record.Snapshot.ID || group.SnapshotDigest != record.Snapshot.Digest {
		errs = append(errs, "recall group does not share the query snapshot")
	}
	if group.OriginalText != record.Snapshot.Original.Text {
		errs = append(errs, "recall group does not show the original question text")
	}
	if len(group.Sources) == 0 {
		errs = append(errs, "recall group has no sources")
	}
	if group.SourceCount != len(group.Sources) {
		errs = append(errs, "recall source_count does not match results_by_source")
	}
	seen := make(map[string]struct{}, len(group.Sources))
	hasOriginal := false
	for _, source := range group.Sources {
		if source.SourceID == "" {
			errs = append(errs, "recall source has empty source_id")
		}
		if _, ok := seen[source.SourceID]; ok {
			errs = append(errs, "duplicate recall source "+source.SourceID)
		}
		seen[source.SourceID] = struct{}{}
		if source.SourceID == domain.SourceOriginal {
			hasOriginal = true
			if source.SourceKind != "original" {
				errs = append(errs, "original source has wrong source_kind")
			}
		} else if source.SourceKind != "rewrite" || source.RewriteVersion <= 0 {
			errs = append(errs, "rewrite source "+source.SourceID+" has no version provenance")
		}
		if source.SnapshotID != record.Snapshot.ID || source.SnapshotDigest != record.Snapshot.Digest {
			errs = append(errs, "source "+source.SourceID+" does not share the query snapshot")
		}
		if len(source.Constraints) == 0 {
			errs = append(errs, "source "+source.SourceID+" has no explicit filter constraints")
		}
		if source.SourceText == "" {
			errs = append(errs, "source "+source.SourceID+" has no visible text")
		}
		if source.ResultCount != len(source.Results) {
			errs = append(errs, "source "+source.SourceID+" result_count mismatch")
		}
		for _, item := range source.Results {
			if item.SourceID != source.SourceID {
				errs = append(errs, "item "+item.ID+" lost its recall source")
			}
		}
	}
	if !hasOriginal {
		errs = append(errs, "recall group is missing the original question source")
	}
	if len(errs) == 0 {
		checks = append(checks, "every_result_carries_source_id")
	}
	return checks, errs
}

func appendUnique(base []string, extra ...string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	for _, v := range base {
		seen[v] = struct{}{}
	}
	for _, v := range extra {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		base = append(base, v)
	}
	return base
}
