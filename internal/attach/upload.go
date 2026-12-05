package attach

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type UploadInput struct {
	TaskID      string        `json:"task_id"`
	TaskVersion string        `json:"task_version"`
	Uploader    string        `json:"uploader"`
	Filename    string        `json:"filename"`
	MediaType   string        `json:"media_type"`
	Content     []byte        `json:"-"`
	Attempt     int           `json:"attempt"`
	RunID       string        `json:"run_id"`
	Channel     string        `json:"channel"`
	DelayMS     int64         `json:"delay_ms"`
	Timeout     time.Duration `json:"-"`
}

type UploadOutput struct {
	Record     *Copy       `json:"record"`
	Attachment *Attachment `json:"attachment"`
	Callback   *Callback   `json:"callback,omitempty"`
	Receipt    *Receipt    `json:"receipt,omitempty"`
}

func (s *Service) Upload(ctx context.Context, input UploadInput) (*UploadOutput, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()

	task, err := s.store.GetTask(strings.TrimSpace(input.TaskID))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.TaskVersion) == "" {
		input.TaskVersion = task.Version
	}
	if strings.TrimSpace(input.Uploader) == "" {
		input.Uploader = task.Uploader
	}
	if strings.TrimSpace(input.TaskVersion) == "" || strings.TrimSpace(input.Uploader) == "" {
		return nil, fmt.Errorf("%w: task version and uploader are required", ErrInvalidRequest)
	}
	if len(input.Content) == 0 {
		return nil, fmt.Errorf("%w: attachment content is empty", ErrInvalidRequest)
	}

	contentHash := ContentHash(input.Content)
	stableKey := StableKey(contentHash, input.TaskVersion, input.Uploader)
	attachmentID := StableAttachmentID(stableKey)
	now := s.now()
	if err := s.store.PutBlob(contentHash, input.Content); err != nil {
		return nil, err
	}

	attachment, err := s.store.GetAttachment(attachmentID)
	if errors.Is(err, ErrNotFound) {
		attachment = &Attachment{
			ID:          attachmentID,
			StableKey:   stableKey,
			ContentHash: contentHash,
			Size:        int64(len(input.Content)),
			TaskID:      task.ID,
			TaskVersion: input.TaskVersion,
			Uploader:    input.Uploader,
			Filename:    input.Filename,
			MediaType:   input.MediaType,
			CopyIDs:     []string{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.store.SaveAttachment(attachment); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	copyID := s.store.NextID("cpy", "cpy")
	attempt := input.Attempt
	if attempt <= 0 {
		attempt = len(s.store.CopiesForAttachment(attachmentID)) + 1
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		runID = s.runID
	}
	channel := strings.TrimSpace(input.Channel)
	if channel == "" {
		channel = SourceAgentRetry
	}

	requestSource := Source{
		Kind:        SourceAgentRetry,
		Name:        "agent-retry-client",
		Version:     "client-v1",
		Uploader:    input.Uploader,
		TaskVersion: input.TaskVersion,
		Channel:     channel,
		RunID:       runID,
		Attempt:     attempt,
		ReceivedAt:  now,
	}
	copyRecord := &Copy{
		ID:                 copyID,
		AttachmentID:       attachmentID,
		StableID:           attachmentID,
		StableKey:          stableKey,
		ContentHash:        contentHash,
		Size:               int64(len(input.Content)),
		Filename:           input.Filename,
		MediaType:          input.MediaType,
		TaskID:             task.ID,
		TaskVersion:        input.TaskVersion,
		Uploader:           input.Uploader,
		Attempt:            attempt,
		AttemptID:          fmt.Sprintf("a%d", attempt),
		TaskStatusAtUpload: task.Status,
		Status:             StatusProcessing,
		Source:             requestSource,
		CleanupState:       "active",
		Evidence: []EvidenceEvent{{
			Kind:    "upload_start",
			At:      now,
			RunID:   runID,
			Attempt: attempt,
			Detail:  map[string]any{"attachment_id": attachmentID, "copy_id": copyID, "stable_key": stableKey},
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.AddCopy(copyRecord); err != nil {
		return nil, err
	}

	mockRequest := MockRequest{
		RequestID:    copyID,
		AttachmentID: attachmentID,
		StableKey:    stableKey,
		ContentHash:  contentHash,
		TaskID:       task.ID,
		TaskVersion:  input.TaskVersion,
		Uploader:     input.Uploader,
		Filename:     input.Filename,
		MediaType:    input.MediaType,
		Attempt:      attempt,
		RunID:        runID,
		Channel:      channel,
		DelayMS:      input.DelayMS,
		Content:      input.Content,
	}

	callContext := ctx
	var cancel context.CancelFunc
	if input.Timeout > 0 {
		callContext, cancel = context.WithTimeout(ctx, input.Timeout)
		defer cancel()
	}
	startedAt := time.Now()
	receipt, uploadErr := s.uploader.Upload(callContext, mockRequest)
	latencyMS := time.Since(startedAt).Milliseconds()
	finishedAt := s.now()

	if uploadErr != nil {
		eventKind := "upload_error"
		copyRecord.Status = StatusFailed
		if errors.Is(uploadErr, context.DeadlineExceeded) || strings.Contains(uploadErr.Error(), "context deadline exceeded") {
			eventKind = "client_timeout"
			copyRecord.Status = StatusTimeout
		}
		copyRecord.UpdatedAt = finishedAt
		copyRecord.Evidence = append(copyRecord.Evidence, EvidenceEvent{
			Kind: eventKind, At: finishedAt, RunID: runID, Attempt: attempt, LatencyMS: latencyMS,
			Detail: map[string]any{"error": uploadErr.Error()},
		})
		if err := s.store.SaveCopy(copyRecord); err != nil {
			return nil, err
		}
		callback, _ := s.PublishDuplicateReport(attachmentID, copyID, fmt.Sprintf("第 %d 次上传未确认，副本已登记待对账", attempt))
		return &UploadOutput{Record: copyRecord, Attachment: attachment, Callback: callback}, uploadErr
	}

	copyRecord.Receipt = receipt
	copyRecord.ReceiptID = receipt.ReceiptID
	copyRecord.ObjectKey = receipt.ObjectKey
	copyRecord.MockTaskStatus = receipt.TaskStatus
	copyRecord.DelayMS = receipt.DelayMS
	copyRecord.Status = StatusReady
	copyRecord.Source = receipt.Source
	copyRecord.UpdatedAt = finishedAt
	copyRecord.Evidence = append(copyRecord.Evidence, EvidenceEvent{
		Kind: "mock_response", At: finishedAt, RunID: runID, Attempt: attempt, LatencyMS: latencyMS,
		Detail: map[string]any{
			"receipt_id":   receipt.ReceiptID,
			"request_id":   receipt.RequestID,
			"task_status":  receipt.TaskStatus,
			"task_version": receipt.TaskVersion,
		},
	})
	if err := s.store.SaveCopy(copyRecord); err != nil {
		return nil, err
	}
	attachment, err = s.reselectCanonical(attachmentID)
	if err != nil {
		return nil, err
	}
	callback, err := s.PublishDuplicateReport(attachmentID, copyID, "retry 上传后生成的重复副本报告")
	if err != nil {
		return nil, err
	}
	return &UploadOutput{Record: copyRecord, Attachment: attachment, Callback: callback, Receipt: receipt}, nil
}

func (s *Service) ApplyReceipt(copyID string, receipt *Receipt) (*Copy, *Attachment, *Callback, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()

	copyRecord, err := s.store.GetCopy(copyID)
	if err != nil {
		return nil, nil, nil, err
	}
	if copyRecord.Status == StatusDeleted {
		return copyRecord, nil, nil, ErrCopyDeleted
	}
	now := s.now()
	copyRecord.Receipt = receipt
	copyRecord.ReceiptID = receipt.ReceiptID
	copyRecord.ObjectKey = receipt.ObjectKey
	copyRecord.MockTaskStatus = receipt.TaskStatus
	copyRecord.DelayMS = receipt.DelayMS
	copyRecord.Status = StatusReady
	copyRecord.Source = receipt.Source
	copyRecord.UpdatedAt = now
	copyRecord.Evidence = append(copyRecord.Evidence, EvidenceEvent{
		Kind: "late_receipt", At: now, RunID: s.runID, Attempt: copyRecord.Attempt,
		Detail: map[string]any{
			"receipt_id":      receipt.ReceiptID,
			"source_uploader": receipt.Source.Uploader,
			"task_status":     receipt.TaskStatus,
			"task_version":    receipt.TaskVersion,
		},
	})
	if err := s.store.SaveCopy(copyRecord); err != nil {
		return nil, nil, nil, err
	}
	attachment, err := s.reselectCanonical(copyRecord.AttachmentID)
	if err != nil {
		return nil, nil, nil, err
	}
	callback, err := s.PublishDuplicateReport(copyRecord.AttachmentID, copyID, "延迟回执对账后生成的最终重复项与保留来源报告")
	if err != nil {
		return nil, nil, nil, err
	}
	return copyRecord, attachment, callback, nil
}

func (s *Service) ReconcileLateReceipt(ctx context.Context, copyID string) (*Copy, *Attachment, *Callback, error) {
	if s.finder == nil {
		return nil, nil, nil, fmt.Errorf("%w: no receipt finder configured", ErrInvalidRequest)
	}
	receipt, err := s.finder.WaitForReceipt(ctx, copyID)
	if err != nil {
		return nil, nil, nil, err
	}
	return s.ApplyReceipt(copyID, receipt)
}
