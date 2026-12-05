package attach

import (
	"fmt"
	"sort"
)

func (s *Service) PublishDuplicateReport(attachmentID, triggerCopyID, summary string) (*Callback, error) {
	attachment, err := s.store.GetAttachment(attachmentID)
	if err != nil {
		return nil, err
	}
	copies := s.store.LiveCopiesForAttachment(attachmentID)
	canonicalID := attachment.CanonicalCopyID
	canonical := findCopy(copies, canonicalID)

	callbackID := s.store.NextID("cb", "cb")
	now := s.now()
	evidence := collectCopyEvidence(copies)
	evidence = append(evidence, EvidenceEvent{
		Kind: CallbackDuplicate, At: now, RunID: s.runID,
		Detail: map[string]any{
			"attachment_id":  attachmentID,
			"copy_total":     fmt.Sprintf("%d", len(copies)),
			"active_copies":  fmt.Sprintf("%d", len(copies)),
			"canonical_copy": canonicalID,
			"trigger_copy":   triggerCopyID,
		},
	})

	callback := &Callback{
		ID:           callbackID,
		Kind:         CallbackDuplicate,
		RunID:        s.runID,
		AttachmentID: attachmentID,
		UploadID:     triggerCopyID,
		StableID:     attachment.ID,
		StableKey:    attachment.StableKey,
		TaskID:       attachment.TaskID,
		TaskVersion:  attachment.TaskVersion,
		Uploader:     attachment.Uploader,
		Status:       "available",
		Duplicates:   copies,
		Summary:      summary,
		Evidence:     evidence,
		CreatedAt:    now,
	}
	if len(copies) > 1 {
		callback.Status = StatusDuplicate
	}
	if canonical != nil {
		callback.RetainedCopyID = canonical.ID
		callback.RetainedSource = &RetainedSource{
			CopyID: canonical.ID,
			Source: canonical.Source,
			Reason: "同一(内容哈希,任务版本,上传者)稳定标识下最早确认成功、回执证据完整的来源副本",
		}
	}
	if err := s.store.AddCallback(callback); err != nil {
		return nil, err
	}
	return callback, nil
}

func (s *Service) PublishCleanupCallback(record *CleanupRecord) (*Callback, error) {
	callbackID := s.store.NextID("cb", "cb")
	now := s.now()
	callback := &Callback{
		ID:        callbackID,
		Kind:      CallbackCleanup,
		RunID:     record.RunID,
		Status:    "cleanup_completed",
		Summary:   fmt.Sprintf("清理完成：删除 %d 份冗余副本，保留 %d 份来源，跳过 %d 份受保护副本", record.RemovedCopies, record.RetainedCopies, record.SkippedCopies),
		Evidence:  append([]EvidenceEvent{}, record.Evidence...),
		CreatedAt: now,
	}
	if err := s.store.AddCallback(callback); err != nil {
		return nil, err
	}
	return callback, nil
}

func findCopy(copies []*Copy, id string) *Copy {
	for _, copyRecord := range copies {
		if copyRecord.ID == id {
			return copyRecord
		}
	}
	return nil
}

func collectCopyEvidence(copies []*Copy) []EvidenceEvent {
	var events []EvidenceEvent
	for _, copyRecord := range copies {
		events = append(events, copyRecord.Evidence...)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	return events
}
