package attach

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakeUploader struct {
	mu       sync.Mutex
	requests []MockRequest
	delay    time.Duration
}

func (uploader *fakeUploader) Upload(ctx context.Context, request MockRequest) (*Receipt, error) {
	uploader.mu.Lock()
	uploader.requests = append(uploader.requests, request)
	delay := uploader.delay
	uploader.mu.Unlock()

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return newMockReceipt(request, delay, time.Now(), "fake-mock-v1"), nil
}

func (uploader *fakeUploader) RequestCount() int {
	uploader.mu.Lock()
	defer uploader.mu.Unlock()
	return len(uploader.requests)
}

func newTestService(t *testing.T, uploader Uploader) (*Service, *Store) {
	t.Helper()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if uploader == nil {
		uploader = &fakeUploader{}
	}
	service := NewService(store, uploader, "test-run")
	return service, store
}

func createTestTask(t *testing.T, service *Service, id, version, uploader string) *Task {
	t.Helper()
	task, err := service.CreateTask(CreateTaskInput{ID: id, Version: version, Uploader: uploader})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return task
}

func uploadTestAttachment(t *testing.T, service *Service, attempt int, content []byte) *UploadOutput {
	t.Helper()
	output, err := service.Upload(context.Background(), UploadInput{
		TaskID:      "task-1",
		TaskVersion: "task-v1",
		Uploader:    "uploader-a",
		Filename:    "report.json",
		MediaType:   "application/json",
		Content:     content,
		Attempt:     attempt,
	})
	if err != nil {
		t.Fatalf("upload attempt %d: %v", attempt, err)
	}
	return output
}
