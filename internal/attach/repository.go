package attach

import (
	"errors"
	"sort"
)

var ErrNotFound = errors.New("attach: record not found")
var ErrCopyDeleted = errors.New("attach: copy already deleted")
var ErrInvalidRequest = errors.New("attach: invalid request")
var ErrConflict = errors.New("attach: conflict")

func (s *Store) CreateTask(task *Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.ID] = task
	return s.persistLocked()
}

func (s *Store) GetTask(id string) (*Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	task, ok := s.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}
	return task, nil
}

func (s *Store) SaveTask(task *Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.ID] = task
	return s.persistLocked()
}

func (s *Store) SaveAttachment(attachment *Attachment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attachments[attachment.ID] = attachment
	return s.persistLocked()
}

func (s *Store) GetAttachment(id string) (*Attachment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	attachment, ok := s.attachments[id]
	if !ok {
		return nil, ErrNotFound
	}
	return attachment, nil
}

func (s *Store) AddCopy(copy *Copy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.copies[copy.ID] = copy
	s.blobRefs[copy.ContentHash]++
	if attachment, ok := s.attachments[copy.AttachmentID]; ok {
		if !containsString(attachment.CopyIDs, copy.ID) {
			attachment.CopyIDs = append(attachment.CopyIDs, copy.ID)
		}
	}
	return s.persistLocked()
}

func (s *Store) SaveCopy(copy *Copy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.copies[copy.ID] = copy
	return s.persistLocked()
}

func (s *Store) GetCopy(id string) (*Copy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copyRecord, ok := s.copies[id]
	if !ok {
		return nil, ErrNotFound
	}
	return copyRecord, nil
}

func (s *Store) DeleteCopyRecord(id, reason, cleanupID string) (*Copy, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copyRecord, ok := s.copies[id]
	if !ok {
		return nil, 0, ErrNotFound
	}
	if copyRecord.Status == StatusDeleted {
		return copyRecord, s.blobRefs[copyRecord.ContentHash], ErrCopyDeleted
	}
	now := nowUTC()
	copyRecord.Status = StatusDeleted
	copyRecord.DeletedAt = &now
	copyRecord.DeleteReason = reason
	copyRecord.DerivedCleanupID = cleanupID
	copyRecord.CleanupState = "removed"
	copyRecord.UpdatedAt = now
	if s.blobRefs[copyRecord.ContentHash] > 0 {
		s.blobRefs[copyRecord.ContentHash]--
	}
	if err := s.persistLocked(); err != nil {
		return nil, 0, err
	}
	return copyRecord, s.blobRefs[copyRecord.ContentHash], nil
}

func (s *Store) AddCallback(callback *Callback) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callbacks = append(s.callbacks, callback)
	return s.persistLocked()
}

func (s *Store) AddCleanup(record *CleanupRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanups = append(s.cleanups, record)
	return s.persistLocked()
}

func (s *Store) BlobRefCount(contentHash string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.blobRefs[contentHash]
}

func (s *Store) BlobRefsSnapshot() map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string]int, len(s.blobRefs))
	for contentHash, count := range s.blobRefs {
		result[contentHash] = count
	}
	return result
}

func (s *Store) ListCopies() []*Copy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Copy, 0, len(s.copies))
	for _, copyRecord := range s.copies {
		result = append(result, copyRecord)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

func (s *Store) CopiesForAttachment(attachmentID string) []*Copy {
	var result []*Copy
	for _, copyRecord := range s.ListCopies() {
		if copyRecord.AttachmentID == attachmentID {
			result = append(result, copyRecord)
		}
	}
	return result
}

func (s *Store) LiveCopiesForAttachment(attachmentID string) []*Copy {
	var result []*Copy
	for _, copyRecord := range s.CopiesForAttachment(attachmentID) {
		if copyRecord.Status != StatusDeleted {
			result = append(result, copyRecord)
		}
	}
	return result
}

func (s *Store) ListCallbacks() []*Callback {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Callback, len(s.callbacks))
	copy(result, s.callbacks)
	return result
}

func (s *Store) ListCleanups() []*CleanupRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*CleanupRecord, len(s.cleanups))
	copy(result, s.cleanups)
	return result
}

func (s *Store) ListTasks() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		result = append(result, task)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
