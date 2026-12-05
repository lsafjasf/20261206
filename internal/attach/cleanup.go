package attach

import (
	"fmt"
	"sort"
)

type CleanupInput struct {
	RunID        string `json:"run_id"`
	DryRun       bool   `json:"dry_run"`
	AttachmentID string `json:"attachment_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

func (s *Service) DeleteCopy(copyID, reason string) (*CleanupRecord, *Copy, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()

	existing, err := s.store.GetCopy(copyID)
	if err != nil {
		return nil, nil, err
	}
	if existing.Status == StatusDeleted {
		return nil, existing, ErrCopyDeleted
	}
	if reason == "" {
		reason = "manual_delete"
	}
	runID := s.runID
	cleanupID := s.store.NextID("cln", "cln")
	now := s.now()

	removed, refAfter, err := s.store.DeleteCopyRecord(copyID, reason, cleanupID)
	if err != nil {
		return nil, removed, err
	}
	removed.Evidence = append(removed.Evidence, EvidenceEvent{
		Kind:    "delete_copy",
		At:      now,
		RunID:   runID,
		Attempt: removed.Attempt,
		Detail: map[string]any{
			"copy_id":        copyID,
			"reason":         reason,
			"blob_ref_after": refAfter,
			"blob_deleted":   false,
		},
	})
	if err := s.store.SaveCopy(removed); err != nil {
		return nil, removed, err
	}
	if _, err := s.reselectCanonical(removed.AttachmentID); err != nil {
		return nil, removed, err
	}

	finishedAt := s.now()
	item := CleanupItem{
		CopyID:       copyID,
		AttachmentID: removed.AttachmentID,
		ContentHash:  removed.ContentHash,
		Size:         removed.Size,
		Action:       ActionRemoved,
		Reason:       fmt.Sprintf("manual delete: %s；仅移除该副本引用，内容 blob 与其他副本不受影响", reason),
		Source:       Source{Kind: SourceAPI, Name: "delete-copy", Version: "v1", RequestID: cleanupID, ReceivedAt: now, FinishedAt: finishedAt},
		BlobRefAfter: refAfter,
		BlobDeleted:  false,
		RemovedAt:    &finishedAt,
	}
	record := &CleanupRecord{
		ID:             cleanupID,
		RunID:          runID,
		DryRun:         false,
		StartedAt:      now,
		FinishedAt:     finishedAt,
		Items:          []CleanupItem{item},
		RemovedCopies:  1,
		RetainedCopies: 0,
		SkippedCopies:  0,
		RemovedBytes:   removed.Size,
		Evidence: []EvidenceEvent{
			{Kind: "cleanup_start", At: now, RunID: runID, Detail: map[string]any{"mode": "manual_delete", "copy_id": copyID}},
			{Kind: "cleanup_remove", At: finishedAt, RunID: runID, Attempt: removed.Attempt, Detail: map[string]any{"copy_id": copyID, "blob_ref_after": refAfter, "blob_deleted": false}},
			{Kind: "cleanup_finish", At: finishedAt, RunID: runID, Detail: map[string]any{"removed": 1, "retained": 0, "skipped": 0}},
		},
	}
	if err := s.store.AddCleanup(record); err != nil {
		return record, removed, err
	}
	if _, err := s.PublishCleanupCallback(record); err != nil {
		return record, removed, err
	}
	return record, removed, nil
}

func (s *Service) CleanupDuplicates(input CleanupInput) (*CleanupRecord, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()

	runID := input.RunID
	if runID == "" {
		runID = s.runID + "-gc"
	}
	cleanupID := s.store.NextID("cln", "cln")
	startedAt := s.now()
	record := &CleanupRecord{
		ID:        cleanupID,
		RunID:     runID,
		DryRun:    input.DryRun,
		StartedAt: startedAt,
		Items:     []CleanupItem{},
		Evidence: []EvidenceEvent{{
			Kind: "cleanup_start", At: startedAt, RunID: runID,
			Detail: map[string]any{"dry_run": input.DryRun, "attachment_id": input.AttachmentID},
		}},
	}

	attachments := s.ListAttachments()
	if input.AttachmentID != "" {
		filtered := make([]*Attachment, 0, 1)
		for _, attachment := range attachments {
			if attachment.ID == input.AttachmentID {
				filtered = append(filtered, attachment)
			}
		}
		attachments = filtered
	}

	for _, attachment := range attachments {
		if _, err := s.reselectCanonical(attachment.ID); err != nil {
			return nil, err
		}
		attachment, err := s.store.GetAttachment(attachment.ID)
		if err != nil {
			return nil, err
		}
		copies := s.store.LiveCopiesForAttachment(attachment.ID)
		sort.SliceStable(copies, func(i, j int) bool {
			if copies[i].Attempt == copies[j].Attempt {
				return copies[i].CreatedAt.Before(copies[j].CreatedAt)
			}
			return copies[i].Attempt < copies[j].Attempt
		})

		for _, copyRecord := range copies {
			if copyRecord.ID == attachment.CanonicalCopyID {
				record.RetainedCopies++
				record.Items = append(record.Items, CleanupItem{
					CopyID:       copyRecord.ID,
					AttachmentID: attachment.ID,
					ContentHash:  copyRecord.ContentHash,
					Size:         copyRecord.Size,
					Action:       ActionRetained,
					Reason:       "canonical_source：稳定标识下保留的来源副本，其他引用仍指向同一逻辑附件",
					Source:       copyRecord.Source,
					BlobRefAfter: s.store.BlobRefCount(copyRecord.ContentHash),
					BlobDeleted:  false,
				})
				continue
			}

			protectedBy := s.ProtectedTaskIDs(copyRecord)
			if len(protectedBy) > 0 {
				record.SkippedCopies++
				record.Items = append(record.Items, CleanupItem{
					CopyID:       copyRecord.ID,
					AttachmentID: attachment.ID,
					ContentHash:  copyRecord.ContentHash,
					Size:         copyRecord.Size,
					Action:       ActionSkipped,
					Reason:       fmt.Sprintf("running_task_protected：任务 [%s] 仍在运行，附件保持可用", joinIDs(protectedBy)),
					Source:       copyRecord.Source,
					BlobRefAfter: s.store.BlobRefCount(copyRecord.ContentHash),
					BlobDeleted:  false,
					ProtectedBy:  protectedBy,
				})
				continue
			}

			if input.DryRun {
				record.SkippedCopies++
				record.Items = append(record.Items, CleanupItem{
					CopyID:       copyRecord.ID,
					AttachmentID: attachment.ID,
					ContentHash:  copyRecord.ContentHash,
					Size:         copyRecord.Size,
					Action:       ActionSkipped,
					Reason:       "dry_run：仅计算冗余副本，不删除记录或对象",
					Source:       copyRecord.Source,
					BlobRefAfter: s.store.BlobRefCount(copyRecord.ContentHash),
					BlobDeleted:  false,
				})
				continue
			}

			finishedAt := s.now()
			removed, refAfter, err := s.store.DeleteCopyRecord(copyRecord.ID, "cleanup_duplicate", cleanupID)
			if err != nil {
				return record, err
			}
			removed.Evidence = append(removed.Evidence, EvidenceEvent{
				Kind: "cleanup_remove", At: finishedAt, RunID: runID, Attempt: removed.Attempt,
				Detail: map[string]any{"copy_id": removed.ID, "blob_ref_after": refAfter, "blob_deleted": false},
			})
			if err := s.store.SaveCopy(removed); err != nil {
				return record, err
			}
			record.RemovedCopies++
			record.RemovedBytes += removed.Size
			record.Items = append(record.Items, CleanupItem{
				CopyID:       removed.ID,
				AttachmentID: attachment.ID,
				ContentHash:  removed.ContentHash,
				Size:         removed.Size,
				Action:       ActionRemoved,
				Reason:       "duplicate_copy：同一稳定附件的冗余重试副本，删除不影响规范来源与其他引用",
				Source:       removed.Source,
				BlobRefAfter: refAfter,
				BlobDeleted:  false,
				RemovedAt:    &finishedAt,
			})
		}
	}

	record.FinishedAt = s.now()
	record.Evidence = append(record.Evidence, EvidenceEvent{
		Kind: "cleanup_finish", At: record.FinishedAt, RunID: runID,
		Detail: map[string]any{
			"removed":  record.RemovedCopies,
			"retained": record.RetainedCopies,
			"skipped":  record.SkippedCopies,
			"dry_run":  input.DryRun,
		},
	})
	if err := s.store.AddCleanup(record); err != nil {
		return record, err
	}
	if !input.DryRun {
		if _, err := s.PublishCleanupCallback(record); err != nil {
			return record, err
		}
	}
	return record, nil
}

func joinIDs(values []string) string {
	result := ""
	for i, value := range values {
		if i > 0 {
			result += ", "
		}
		result += value
	}
	return result
}
