package attach

import (
	"context"
	"sync"
	"testing"
)

func TestUploadRetriesConvergeAndDeleteCopyKeepsOtherReferences(t *testing.T) {
	service, store := newTestService(t, &fakeUploader{})
	createTestTask(t, service, "task-1", "task-v1", "uploader-a")
	content := []byte(`{"report":"stable"}`)

	first := uploadTestAttachment(t, service, 1, content)
	second := uploadTestAttachment(t, service, 2, content)
	third := uploadTestAttachment(t, service, 3, content)
	attachmentID := first.Attachment.ID

	for _, output := range []*UploadOutput{first, second, third} {
		if output.Attachment.ID != attachmentID || output.Record.StableID != attachmentID {
			t.Fatalf("retry produced different identity: %+v", output.Record)
		}
	}
	if copies := store.LiveCopiesForAttachment(attachmentID); len(copies) != 3 {
		t.Fatalf("expected 3 live copies, got %d", len(copies))
	}
	attachment, err := store.GetAttachment(attachmentID)
	if err != nil {
		t.Fatal(err)
	}
	if attachment.CanonicalCopyID != "cpy-000001" {
		t.Fatalf("unexpected canonical copy %q", attachment.CanonicalCopyID)
	}

	if _, _, err := service.DeleteCopy("cpy-000003", "test delete redundant copy"); err != nil {
		t.Fatalf("delete cpy-000003: %v", err)
	}
	if contentAgain, copy, err := service.ReadCanonicalContent(attachmentID); err != nil || string(contentAgain) != string(content) || copy.ID != "cpy-000001" {
		t.Fatalf("canonical read after deleting duplicate failed: content=%q copy=%+v err=%v", contentAgain, copy, err)
	}
	if contentAgain, _, err := service.ReadCopyContent("cpy-000002"); err != nil || string(contentAgain) != string(content) {
		t.Fatalf("other copy cpy-000002 not readable: %v", err)
	}
	if _, _, err := service.ReadCopyContent("cpy-000003"); !isCopyDeletedError(err) {
		t.Fatalf("deleted copy should return ErrCopyDeleted, got %v", err)
	}

	if _, _, err := service.DeleteCopy("cpy-000001", "test delete canonical"); err != nil {
		t.Fatalf("delete canonical cpy-000001: %v", err)
	}
	contentAfterCanonicalDelete, canonical, err := service.ReadCanonicalContent(attachmentID)
	if err != nil {
		t.Fatalf("logical attachment should remain available after canonical deletion: %v", err)
	}
	if string(contentAfterCanonicalDelete) != string(content) || canonical.ID != "cpy-000002" {
		t.Fatalf("canonical promotion failed: copy=%s content=%q", canonical.ID, contentAfterCanonicalDelete)
	}
	if refs := store.BlobRefCount(ContentHash(content)); refs != 1 {
		t.Fatalf("expected one remaining blob reference, got %d", refs)
	}
	if _, err := store.ReadBlob(ContentHash(content)); err != nil {
		t.Fatalf("shared blob was removed: %v", err)
	}
	if err := CheckDiskState(store.Dir()); err != nil {
		t.Fatalf("disk state check: %v", err)
	}
}

func TestCleanupProtectsRunningTaskThenRemovesDuplicate(t *testing.T) {
	service, store := newTestService(t, &fakeUploader{})
	createTestTask(t, service, "task-1", "task-v1", "uploader-a")
	content := []byte("running task attachment")
	first := uploadTestAttachment(t, service, 1, content)
	second := uploadTestAttachment(t, service, 2, content)
	_ = first
	_ = second

	running, err := service.CleanupDuplicates(CleanupInput{})
	if err != nil {
		t.Fatal(err)
	}
	if running.RemovedCopies != 0 || running.RetainedCopies != 1 || running.SkippedCopies != 1 {
		t.Fatalf("unexpected running cleanup counts: %+v", running)
	}
	protected := findCleanupItem(running, "cpy-000002")
	if protected == nil || protected.Action != ActionSkipped || !containsString(protected.ProtectedBy, "task-1") {
		t.Fatalf("noncanonical copy was not protected: %+v", protected)
	}
	if _, _, err := service.ReadCopyContent("cpy-000002"); err != nil {
		t.Fatalf("protected running-task copy became unavailable: %v", err)
	}

	if _, err := service.UpdateTaskStatus("task-1", TaskCompleted, "done"); err != nil {
		t.Fatal(err)
	}
	done, err := service.CleanupDuplicates(CleanupInput{})
	if err != nil {
		t.Fatal(err)
	}
	if done.RemovedCopies != 1 || done.RetainedCopies != 1 || done.SkippedCopies != 0 {
		t.Fatalf("unexpected completed cleanup counts: %+v", done)
	}
	removed := findCleanupItem(done, "cpy-000002")
	if removed == nil || removed.Action != ActionRemoved || removed.BlobRefAfter != 1 {
		t.Fatalf("expected cpy-000002 removed with one blob ref left: %+v", removed)
	}
	if _, _, err := service.ReadCanonicalContent(first.Attachment.ID); err != nil {
		t.Fatalf("canonical attachment unavailable after cleanup: %v", err)
	}
	if _, _, err := service.ReadCopyContent("cpy-000002"); !isCopyDeletedError(err) {
		t.Fatalf("cleaned copy should be deleted, got %v", err)
	}
	if err := CheckDiskState(store.Dir()); err != nil {
		t.Fatalf("disk state check: %v", err)
	}
}

func TestDemoRunProducesPassingEvidence(t *testing.T) {
	report, err := RunDemo(context.Background(), DemoConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("RunDemo: %v", err)
	}
	if !report.OK {
		for _, check := range report.Checks {
			if !check.Pass {
				t.Errorf("failed check %s: %s", check.Name, check.Detail)
			}
		}
		t.Fatal("demo report not ok")
	}
	if len(report.Checks) < 20 {
		t.Fatalf("expected at least 20 checks, got %d", len(report.Checks))
	}
	if len(report.FinalCallback.Duplicates) != 3 || report.FinalCallback.RetainedCopyID != "cpy-000002" {
		t.Fatalf("unexpected final callback: %+v", report.FinalCallback)
	}
	if err := CheckDiskState(report.DataDir); err != nil {
		t.Fatalf("CheckDiskState: %v", err)
	}
}

func TestConcurrentUploadsSameTupleConverge(t *testing.T) {
	uploader := &fakeUploader{}
	service, store := newTestService(t, uploader)
	createTestTask(t, service, "task-1", "task-v1", "uploader-a")
	content := []byte("concurrent attachment")

	const count = 20
	var waitGroup sync.WaitGroup
	errs := make(chan error, count)
	ids := make(chan string, count)
	for attempt := 1; attempt <= count; attempt++ {
		waitGroup.Add(1)
		go func(attempt int) {
			defer waitGroup.Done()
			output, err := service.Upload(context.Background(), UploadInput{
				TaskID: "task-1", TaskVersion: "task-v1", Uploader: "uploader-a",
				Content: content, Attempt: attempt,
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- output.Attachment.ID
		}(attempt)
	}
	waitGroup.Wait()
	close(errs)
	close(ids)
	for err := range errs {
		t.Fatalf("concurrent upload: %v", err)
	}
	expectedID := StableAttachmentIDFromParts(ContentHash(content), "task-v1", "uploader-a")
	for id := range ids {
		if id != expectedID {
			t.Fatalf("concurrent uploads diverged: %s != %s", id, expectedID)
		}
	}
	if copies := store.ListCopies(); len(copies) != count {
		t.Fatalf("expected %d copy records, got %d", count, len(copies))
	}
	if uploader.RequestCount() != count {
		t.Fatalf("mock uploader received %d requests, expected %d", uploader.RequestCount(), count)
	}
}

func TestStoreReopensPersistedRecords(t *testing.T) {
	dir := t.TempDir()
	firstStore, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(firstStore, &fakeUploader{}, "persist-test")
	createTestTask(t, service, "task-1", "task-v1", "uploader-a")
	output := uploadTestAttachment(t, service, 1, []byte("persisted"))

	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.ListCopies()) != 1 || len(reopened.ListTasks()) != 1 {
		t.Fatalf("records did not survive reopen: copies=%d tasks=%d", len(reopened.ListCopies()), len(reopened.ListTasks()))
	}
	copyRecord, err := reopened.GetCopy(output.Record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copyRecord.AttachmentID != output.Attachment.ID || copyRecord.Status != StatusReady {
		t.Fatalf("unexpected reopened copy: %+v", copyRecord)
	}
	if err := CheckDiskState(dir); err != nil {
		t.Fatal(err)
	}
}

func isCopyDeletedError(err error) bool {
	return err != nil && containsError(err, ErrCopyDeleted)
}
