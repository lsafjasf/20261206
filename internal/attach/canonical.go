package attach

import (
	"sort"
	"time"
)

func (s *Service) reselectCanonical(attachmentID string) (*Attachment, error) {
	attachment, err := s.store.GetAttachment(attachmentID)
	if err != nil {
		return nil, err
	}
	copies := s.store.LiveCopiesForAttachment(attachmentID)
	canonical := chooseCanonical(copies)
	now := s.now()

	liveIDs := make([]string, 0, len(copies))
	for _, copyRecord := range copies {
		liveIDs = append(liveIDs, copyRecord.ID)
		isCanonical := canonical != nil && copyRecord.ID == canonical.ID
		copyRecord.IsCanonical = isCanonical
		copyRecord.UpdatedAt = now
		if isCanonical {
			copyRecord.CleanupState = "retained"
			copyRecord.DuplicateOf = ""
			copyRecord.DuplicateIDs = duplicateIDs(liveIDs, copyRecord.ID)
		} else {
			copyRecord.CleanupState = "active"
			if canonical != nil {
				copyRecord.DuplicateOf = canonical.ID
				copyRecord.DuplicateIDs = []string{canonical.ID}
			}
		}
		if err := s.store.SaveCopy(copyRecord); err != nil {
			return nil, err
		}
	}

	if canonical != nil {
		attachment.CanonicalCopyID = canonical.ID
	}
	attachment.UpdatedAt = now
	if err := s.store.SaveAttachment(attachment); err != nil {
		return nil, err
	}
	return attachment, nil
}

func chooseCanonical(copies []*Copy) *Copy {
	var candidates []*Copy
	for _, copyRecord := range copies {
		if copyRecord.Status == StatusReady && copyRecord.Receipt != nil {
			candidates = append(candidates, copyRecord)
		}
	}
	if len(candidates) == 0 {
		for _, copyRecord := range copies {
			if copyRecord.Status != StatusDeleted {
				candidates = append(candidates, copyRecord)
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left := canonicalTime(candidates[i])
		right := canonicalTime(candidates[j])
		if left.Equal(right) {
			return candidates[i].ID < candidates[j].ID
		}
		return left.Before(right)
	})
	return candidates[0]
}

func canonicalTime(copyRecord *Copy) time.Time {
	if copyRecord.Receipt != nil && !copyRecord.Receipt.RespondedAt.IsZero() {
		return copyRecord.Receipt.RespondedAt
	}
	if !copyRecord.UpdatedAt.IsZero() {
		return copyRecord.UpdatedAt
	}
	return copyRecord.CreatedAt
}

func duplicateIDs(allIDs []string, canonicalID string) []string {
	result := make([]string, 0, len(allIDs)-1)
	for _, id := range allIDs {
		if id != canonicalID {
			result = append(result, id)
		}
	}
	sort.Strings(result)
	return result
}
