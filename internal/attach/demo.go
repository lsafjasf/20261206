package attach

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const demoSample = `{
  "agent": "feedback-agent",
  "scenario": "retry-duplicate-attachment",
  "task_version": "task-v2026.12.06-0011",
  "uploader": "agent-feedback-4-0011",
  "report": "agent generated attachment payload with stable identity"
}`

const (
	DefaultDemoRunID = "uid4-0011-baseline"
	demoRunID        = DefaultDemoRunID
	demoTaskID       = "task-run-001"
	demoVersion      = "task-v2026.12.06-0011"
	demoUploader     = "agent-feedback-4-0011"
	demoFilename     = "agent-report.json"
	demoLateDelayMS  = int64(220)
	demoFastDelayMS  = int64(20)
	demoTimeoutMS    = int64(60)
)

type DemoConfig struct {
	DataDir string
	RunID   string
	Quick   bool
}

func RunDemo(ctx context.Context, config DemoConfig) (*DemoReport, error) {
	dataDir := config.DataDir
	if dataDir == "" {
		dataDir = "data"
	}
	runID := config.RunID
	if runID == "" {
		runID = demoRunID
	}

	store, err := OpenStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open demo store: %w", err)
	}
	mock := NewMockServer(20 * time.Millisecond)
	defer mock.Close()
	uploader := NewHTTPUploader(mock.BaseURL())
	service := NewService(store, uploader, runID, WithReceiptFinder(mock.Gateway))

	content := []byte(demoSample)
	contentHash := ContentHash(content)
	baseID := StableAttachmentIDFromParts(contentHash, demoVersion, demoUploader)
	identityChecks := buildIdentityChecks(contentHash, baseID)
	checks := make([]ReportCheck, 0, 24)
	addCheck := func(name string, pass bool, detail string) {
		checks = append(checks, ReportCheck{Name: name, Pass: pass, Detail: detail})
	}

	task, err := service.CreateTask(CreateTaskInput{
		ID: demoTaskID, Version: demoVersion, Uploader: demoUploader,
		Source: Source{Kind: SourceAPI, Name: "demo-runner", Version: "v1", ReceivedAt: nowUTC()},
	})
	if err != nil {
		return nil, fmt.Errorf("create demo task: %w", err)
	}

	first, firstErr := service.Upload(ctx, UploadInput{
		TaskID: demoTaskID, TaskVersion: demoVersion, Uploader: demoUploader,
		Filename: demoFilename, MediaType: "application/json", Content: content,
		Attempt: 1, RunID: runID, Channel: SourceAgentRetry,
		DelayMS: demoLateDelayMS, Timeout: time.Duration(demoTimeoutMS) * time.Millisecond,
	})
	if first == nil || first.Record == nil {
		return nil, fmt.Errorf("first upload did not register a copy: %w", firstErr)
	}
	firstTimeout := firstErr != nil && (first.Record.Status == StatusTimeout)
	addCheck("attempt1_client_timeout", firstTimeout,
		fmt.Sprintf("首次尝试在 %dms 后超时：%v；副本 %s 已登记", demoTimeoutMS, firstErr, first.Record.ID))

	second, err := service.Upload(ctx, UploadInput{
		TaskID: demoTaskID, TaskVersion: demoVersion, Uploader: demoUploader,
		Filename: demoFilename, MediaType: "application/json", Content: content,
		Attempt: 2, RunID: runID, Channel: SourceAgentRetry,
		DelayMS: demoFastDelayMS, Timeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("second upload: %w", err)
	}
	third, err := service.Upload(ctx, UploadInput{
		TaskID: demoTaskID, TaskVersion: demoVersion, Uploader: demoUploader,
		Filename: demoFilename, MediaType: "application/json", Content: content,
		Attempt: 3, RunID: runID, Channel: SourceAgentRetry,
		DelayMS: demoFastDelayMS, Timeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("third upload: %w", err)
	}

	attachmentID := second.Attachment.ID
	addCheck("stable_id_converges_on_retry",
		first.Record.StableID == baseID && second.Record.StableID == baseID && third.Record.StableID == baseID,
		fmt.Sprintf("三次尝试稳定附件 ID 均为 %s", baseID))
	copyIDs := []string{first.Record.ID, second.Record.ID, third.Record.ID}
	addCheck("three_copy_records", len(store.CopiesForAttachment(attachmentID)) >= 3,
		fmt.Sprintf("重试产生副本：[%s %s %s]", copyIDs[0], copyIDs[1], copyIDs[2]))
	addCheck("receipt_preserves_version_status_source",
		second.Record.Receipt != nil && second.Record.Receipt.TaskVersion == demoVersion &&
			second.Record.Receipt.TaskStatus == StatusProcessing && second.Record.Receipt.Source.Uploader == demoUploader,
		fmt.Sprintf("回执保留 version=%s status=%s uploader=%s", demoVersion, StatusProcessing, demoUploader))

	reconciled, _, finalCallback, err := service.ReconcileLateReceipt(ctx, first.Record.ID)
	if err != nil {
		return nil, fmt.Errorf("reconcile late receipt: %w", err)
	}
	lateOK := reconciled.Receipt != nil && reconciled.Receipt.ReceiptID != "" &&
		reconciled.Receipt.TaskVersion == demoVersion && reconciled.Receipt.TaskStatus == StatusProcessing
	addCheck("mock_late_response_arrived", lateOK,
		fmt.Sprintf("mock 延迟 %dms 后回传回执 %s，版本=%s 状态=%s", demoLateDelayMS, reconciled.Receipt.ReceiptID, demoVersion, StatusProcessing))
	addCheck("late_receipt_reconciled", reconciled.Status == StatusReady && reconciled.Source.Kind == SourceLocalMock,
		fmt.Sprintf("超时副本 %s 已凭延迟回执补全版本/状态/来源", first.Record.ID))

	finalCallbackCopy := cloneCallbackForReport(finalCallback)
	addCheck("callback_shows_duplicates_and_source",
		finalCallback != nil && len(finalCallback.Duplicates) == 3 && finalCallback.RetainedCopyID == second.Record.ID,
		fmt.Sprintf("回传记录列出 3 份重复项，保留来源 %s", second.Record.ID))

	if _, err := service.AttachTaskReference(demoTaskID, attachmentID, second.Record.ID); err != nil {
		return nil, fmt.Errorf("attach task reference: %w", err)
	}

	deletedRecord, _, err := service.DeleteCopy(third.Record.ID, "demo: 删除一个重试副本，验证引用安全")
	if err != nil {
		return nil, fmt.Errorf("delete third copy: %w", err)
	}
	canonicalContent, canonicalCopy, err := service.ReadCanonicalContent(attachmentID)
	if err != nil {
		return nil, fmt.Errorf("read canonical after delete: %w", err)
	}
	firstContent, _, err := service.ReadCopyContent(first.Record.ID)
	if err != nil {
		return nil, fmt.Errorf("read reconciled copy after delete: %w", err)
	}
	readSafe := string(canonicalContent) == demoSample && string(firstContent) == demoSample &&
		ContentHash(canonicalContent) == contentHash && canonicalCopy.ID == second.Record.ID
	addCheck("delete_one_copy_keeps_others", readSafe,
		fmt.Sprintf("删除 %s 后仍可经规范副本 %s 与副本 %s 读取同一内容（哈希 %s）", third.Record.ID, second.Record.ID, first.Record.ID, contentHash))

	cleanupRunning, err := service.CleanupDuplicates(CleanupInput{RunID: runID + "-pin"})
	if err != nil {
		return nil, fmt.Errorf("cleanup while running: %w", err)
	}
	runningItem := findCleanupItem(cleanupRunning, first.Record.ID)
	canonicalItemRunning := findCleanupItem(cleanupRunning, second.Record.ID)
	protectOK := runningItem != nil && runningItem.Action == ActionSkipped &&
		containsString(runningItem.ProtectedBy, demoTaskID) &&
		canonicalItemRunning != nil && canonicalItemRunning.Action == ActionRetained
	addCheck("cleanup_protects_running_task", protectOK,
		fmt.Sprintf("运行任务 %s 期间：%s=%s（保护 %v），%s=%s", demoTaskID, first.Record.ID, actionLabel(runningItem), runningItem.ProtectedBy, second.Record.ID, actionLabel(canonicalItemRunning)))
	if _, _, err := service.ReadCopyContent(first.Record.ID); err != nil {
		return nil, fmt.Errorf("protected copy became unavailable: %w", err)
	}

	if _, err := service.UpdateTaskStatus(demoTaskID, TaskCompleted, "demo scenario verified"); err != nil {
		return nil, fmt.Errorf("complete task: %w", err)
	}
	cleanupDone, err := service.CleanupDuplicates(CleanupInput{RunID: runID + "-gc"})
	if err != nil {
		return nil, fmt.Errorf("cleanup after complete: %w", err)
	}
	doneItem := findCleanupItem(cleanupDone, first.Record.ID)
	canonicalItemDone := findCleanupItem(cleanupDone, second.Record.ID)
	_, _, canonicalReadErr := service.ReadCanonicalContent(attachmentID)
	_, _, deletedReadErr := service.ReadCopyContent(first.Record.ID)
	cleanupOK := doneItem != nil && doneItem.Action == ActionRemoved &&
		canonicalItemDone != nil && canonicalItemDone.Action == ActionRetained &&
		canonicalReadErr == nil && errorsIsCopyDeleted(deletedReadErr)
	addCheck("cleanup_removes_redundant_after_task_done", cleanupOK,
		fmt.Sprintf("任务完成后 %s=removed，%s=retained；规范副本内容仍可读（ref=%d）", first.Record.ID, second.Record.ID, canonicalItemDone.BlobRefAfter))

	for _, identity := range identityChecks {
		addCheck("identity:"+identity.Case, identity.Same == (identity.IDOne == identity.IDTwo), identity.Detail())
	}
	checks = addArtifactChecks(dataDir, checks)

	report := &DemoReport{
		OK:                          allChecksPass(checks),
		DataDir:                     dataDir,
		RunID:                       runID,
		AttachmentID:                attachmentID,
		ContentHash:                 contentHash,
		CopyIDs:                     copyIDs,
		ReconciledCopies:            []string{first.Record.ID},
		DeletedCopyID:               third.Record.ID,
		ReadViaCanonicalAfterDelete: readSafe,
		CleanupWhileRunning:         cleanupRunning,
		CleanupAfterComplete:        cleanupDone,
		FinalCallback:               finalCallbackCopy,
		MockRequestCount:            len(mock.Gateway.SnapshotRequests()),
		IdentityChecks:              identityChecks,
		Files: map[string]string{
			"state":     filepath.ToSlash(filepath.Join(dataDir, "state.json")),
			"uploads":   filepath.ToSlash(filepath.Join(dataDir, "uploads.json")),
			"callbacks": filepath.ToSlash(filepath.Join(dataDir, "callbacks.json")),
			"cleanup":   filepath.ToSlash(filepath.Join(dataDir, "cleanups.json")),
			"tasks":     filepath.ToSlash(filepath.Join(dataDir, "tasks.json")),
			"blobs":     filepath.ToSlash(filepath.Join(dataDir, "blobs")),
			"report":    filepath.ToSlash(filepath.Join(dataDir, "demo-report.json")),
		},
		Checks: checks,
	}
	if err := writeJSONAtomic(filepath.Join(dataDir, "demo-report.json"), report); err != nil {
		return report, fmt.Errorf("write demo report: %w", err)
	}
	reportPath := filepath.Join(dataDir, "demo-report.json")
	for i := range report.Checks {
		if report.Checks[i].Name == "json_artifact:report" {
			report.Checks[i].Pass = fileExists(reportPath)
			report.Checks[i].Detail = reportPath
		}
	}
	report.OK = allChecksPass(report.Checks)
	if err := writeJSONAtomic(reportPath, report); err != nil {
		return report, fmt.Errorf("rewrite demo report: %w", err)
	}
	if !report.OK {
		return report, fmt.Errorf("demo verification failed")
	}
	_ = deletedRecord
	_ = task
	return report, nil
}

func buildIdentityChecks(contentHash, baseID string) []IdentityCheck {
	otherContent := ContentHash([]byte(demoSample + "\n// changed"))
	return []IdentityCheck{
		{Case: "same tuple retries converge", IDOne: baseID, IDTwo: StableAttachmentIDFromParts(contentHash, demoVersion, demoUploader), Same: true},
		{Case: "different content hash", IDOne: baseID, IDTwo: StableAttachmentIDFromParts(otherContent, demoVersion, demoUploader), Same: false},
		{Case: "different task version", IDOne: baseID, IDTwo: StableAttachmentIDFromParts(contentHash, "task-v-other", demoUploader), Same: false},
		{Case: "different uploader", IDOne: baseID, IDTwo: StableAttachmentIDFromParts(contentHash, demoVersion, "other-agent"), Same: false},
	}
}

func (c IdentityCheck) Detail() string {
	if c.Same {
		return fmt.Sprintf("%s => %s vs %s", c.Case, c.IDOne, c.IDTwo)
	}
	return fmt.Sprintf("%s => %s vs %s", c.Case, c.IDOne, c.IDTwo)
}

func findCleanupItem(record *CleanupRecord, copyID string) *CleanupItem {
	if record == nil {
		return nil
	}
	for i := range record.Items {
		if record.Items[i].CopyID == copyID {
			return &record.Items[i]
		}
	}
	return nil
}

func actionLabel(item *CleanupItem) string {
	if item == nil {
		return "missing"
	}
	return item.Action
}

func errorsIsCopyDeleted(err error) bool { return err != nil && containsError(err, ErrCopyDeleted) }

func containsError(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		unwrapped, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = unwrapped.Unwrap()
	}
	return false
}

func allChecksPass(checks []ReportCheck) bool {
	for _, check := range checks {
		if !check.Pass {
			return false
		}
	}
	return true
}

func cloneCallbackForReport(callback *Callback) *Callback {
	if callback == nil {
		return nil
	}
	data, err := json.Marshal(callback)
	if err != nil {
		return callback
	}
	var cloned Callback
	if err := json.Unmarshal(data, &cloned); err != nil {
		return callback
	}
	return &cloned
}

func addArtifactChecks(dataDir string, checks []ReportCheck) []ReportCheck {
	artifactNames := map[string]string{
		"json_artifact:state":     "state.json",
		"json_artifact:uploads":   "uploads.json",
		"json_artifact:callbacks": "callbacks.json",
		"json_artifact:cleanup":   "cleanups.json",
		"json_artifact:tasks":     "tasks.json",
		"json_artifact:report":    "demo-report.json",
	}
	for name, filename := range artifactNames {
		path := filepath.Join(dataDir, filename)
		checks = append(checks, ReportCheck{Name: name, Pass: fileExists(path), Detail: path})
	}
	checks = append(checks, ReportCheck{Name: "json_artifact:blobs", Pass: dirExists(filepath.Join(dataDir, "blobs")), Detail: filepath.Join(dataDir, "blobs")})
	return checks
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
