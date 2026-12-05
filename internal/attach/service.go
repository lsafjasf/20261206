package attach

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type Service struct {
	store    *Store
	uploader Uploader
	finder   ReceiptFinder
	runID    string
	now      func() time.Time

	uploadMu sync.Mutex
}

type ReceiptFinder interface {
	FindReceipt(requestID string) (*Receipt, bool)
	WaitForReceipt(ctx context.Context, requestID string) (*Receipt, error)
}

type ServiceOption func(*Service)

func WithReceiptFinder(finder ReceiptFinder) ServiceOption {
	return func(service *Service) { service.finder = finder }
}

func NewService(store *Store, uploader Uploader, runID string, options ...ServiceOption) *Service {
	if strings.TrimSpace(runID) == "" {
		runID = "attachsvc-run"
	}
	service := &Service{
		store:    store,
		uploader: uploader,
		runID:    runID,
		now:      nowUTC,
	}
	for _, option := range options {
		option(service)
	}
	return service
}

func (s *Service) Store() *Store { return s.store }
func (s *Service) RunID() string { return s.runID }

type CreateTaskInput struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Uploader string `json:"uploader"`
	Source   Source `json:"source"`
}

func (s *Service) CreateTask(input CreateTaskInput) (*Task, error) {
	input.ID = strings.TrimSpace(input.ID)
	input.Version = strings.TrimSpace(input.Version)
	if input.ID == "" || input.Version == "" {
		return nil, fmt.Errorf("%w: task id and version are required", ErrInvalidRequest)
	}
	if _, err := s.store.GetTask(input.ID); err == nil {
		return nil, fmt.Errorf("%w: task %q already exists", ErrConflict, input.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	now := s.now()
	source := input.Source
	if source.Kind == "" {
		source = Source{Kind: SourceAPI, Name: "attachsvc-api", Version: "v1", ReceivedAt: now}
	}
	task := &Task{
		ID:        input.ID,
		Version:   input.Version,
		Uploader:  input.Uploader,
		Status:    TaskRunning,
		Source:    source,
		CreatedAt: now,
		UpdatedAt: now,
		Evidence: []EvidenceEvent{{
			Kind: "task_created", At: now, RunID: s.runID,
			Detail: map[string]any{"task_id": input.ID, "task_version": input.Version},
		}},
	}
	if err := s.store.CreateTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Service) GetTask(id string) (*Task, error) { return s.store.GetTask(id) }

func (s *Service) UpdateTaskStatus(id, status, reason string) (*Task, error) {
	task, err := s.store.GetTask(id)
	if err != nil {
		return nil, err
	}
	if status != TaskRunning && status != TaskCompleted && status != TaskCanceled {
		return nil, fmt.Errorf("%w: unknown task status %q", ErrInvalidRequest, status)
	}
	now := s.now()
	task.Status = status
	task.UpdatedAt = now
	if status != TaskRunning && task.CompletedAt == nil {
		task.CompletedAt = &now
	}
	task.Evidence = append(task.Evidence, EvidenceEvent{
		Kind: "task_status_changed", At: now, RunID: s.runID,
		Detail: map[string]any{"task_id": id, "status": status, "reason": reason},
	})
	if err := s.store.SaveTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Service) AttachTaskReference(taskID, attachmentID, copyID string) (*Task, error) {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetAttachment(attachmentID); err != nil {
		return nil, err
	}
	now := s.now()
	if !hasTaskRef(task.Refs, attachmentID, copyID) {
		task.Refs = append(task.Refs, TaskRef{
			AttachmentID: attachmentID,
			CopyID:       copyID,
			AcquiredAt:   now,
		})
	}
	task.UpdatedAt = now
	task.Evidence = append(task.Evidence, EvidenceEvent{
		Kind: "task_reference_attached", At: now, RunID: s.runID,
		Detail: map[string]any{"task_id": taskID, "attachment_id": attachmentID, "copy_id": copyID},
	})
	if err := s.store.SaveTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

func hasTaskRef(refs []TaskRef, attachmentID, copyID string) bool {
	for _, ref := range refs {
		if ref.AttachmentID == attachmentID && (copyID == "" || ref.CopyID == copyID || ref.CopyID == "") {
			return true
		}
	}
	return false
}

func (s *Service) GetAttachment(id string) (*Attachment, error) {
	return s.store.GetAttachment(id)
}

func (s *Service) ListAttachments() []*Attachment {
	attachments := make([]*Attachment, 0)
	for _, copy := range s.store.ListCopies() {
		if attachment, err := s.store.GetAttachment(copy.AttachmentID); err == nil {
			attachments = append(attachments, attachment)
		}
	}
	seen := map[string]bool{}
	unique := attachments[:0]
	for _, attachment := range attachments {
		if seen[attachment.ID] {
			continue
		}
		seen[attachment.ID] = true
		unique = append(unique, attachment)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].ID < unique[j].ID })
	return unique
}

func (s *Service) ReadCopyContent(copyID string) ([]byte, *Copy, error) {
	copyRecord, err := s.store.GetCopy(copyID)
	if err != nil {
		return nil, nil, err
	}
	if copyRecord.Status == StatusDeleted {
		return nil, copyRecord, ErrCopyDeleted
	}
	content, err := s.store.ReadBlob(copyRecord.ContentHash)
	if err != nil {
		return nil, copyRecord, fmt.Errorf("read blob for copy %s: %w", copyID, err)
	}
	if actual := ContentHash(content); actual != copyRecord.ContentHash {
		return nil, copyRecord, fmt.Errorf("content hash mismatch for copy %s: stored %s actual %s", copyID, copyRecord.ContentHash, actual)
	}
	return content, copyRecord, nil
}

func (s *Service) ReadCanonicalContent(attachmentID string) ([]byte, *Copy, error) {
	attachment, err := s.store.GetAttachment(attachmentID)
	if err != nil {
		return nil, nil, err
	}
	if attachment.CanonicalCopyID == "" {
		return nil, nil, fmt.Errorf("%w: attachment %s has no canonical copy", ErrNotFound, attachmentID)
	}
	return s.ReadCopyContent(attachment.CanonicalCopyID)
}

func (s *Service) ProtectedTaskIDs(copyRecord *Copy) []string {
	protected := map[string]bool{}
	for _, task := range s.store.ListTasks() {
		if task.Status != TaskRunning {
			continue
		}
		if task.ID == copyRecord.TaskID {
			protected[task.ID] = true
		}
		for _, ref := range task.Refs {
			if ref.AttachmentID == copyRecord.AttachmentID || ref.CopyID == copyRecord.ID {
				protected[task.ID] = true
			}
		}
	}
	result := make([]string, 0, len(protected))
	for taskID := range protected {
		result = append(result, taskID)
	}
	sort.Strings(result)
	return result
}
