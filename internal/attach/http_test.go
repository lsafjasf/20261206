package attach

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPServiceWorkflow(t *testing.T) {
	service, _ := newTestService(t, &fakeUploader{})
	testServer := httptest.NewServer(NewHTTPServer(service).Handler())
	defer testServer.Close()
	client := testServer.Client()
	baseURL := testServer.URL

	status, body := doJSONRequest(t, client, http.MethodPost, baseURL+"/v1/tasks", map[string]string{
		"id": "http-task", "version": "v9", "uploader": "http-agent",
	})
	if status != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", status, body)
	}

	content := []byte("http attachment content")
	encoded := base64.StdEncoding.EncodeToString(content)
	var firstOutput UploadOutput
	for attempt := 1; attempt <= 3; attempt++ {
		status, body = doJSONRequest(t, client, http.MethodPost, baseURL+"/v1/attachments", map[string]any{
			"task_id": "http-task", "task_version": "v9", "uploader": "http-agent",
			"filename": "report.json", "media_type": "application/json",
			"content_base64": encoded, "attempt": attempt,
		})
		if status != http.StatusCreated {
			t.Fatalf("upload attempt %d status=%d body=%s", attempt, status, body)
		}
		var output UploadOutput
		if err := json.Unmarshal(body, &output); err != nil {
			t.Fatal(err)
		}
		if attempt == 1 {
			firstOutput = output
		}
		if output.Attachment.ID != firstOutput.Attachment.ID {
			t.Fatalf("HTTP retries changed stable id: %s != %s", output.Attachment.ID, firstOutput.Attachment.ID)
		}
	}
	attachmentID := firstOutput.Attachment.ID

	status, body = doJSONRequest(t, client, http.MethodGet, baseURL+"/v1/attachments/"+attachmentID, nil)
	if status != http.StatusOK {
		t.Fatalf("get attachment status=%d body=%s", status, body)
	}
	var detail attachmentDetail
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Copies) != 3 {
		t.Fatalf("expected 3 copies in detail, got %d", len(detail.Copies))
	}

	response, err := client.Get(baseURL + "/v1/attachments/" + attachmentID + "/content")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	downloaded, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !bytes.Equal(downloaded, content) {
		t.Fatalf("canonical download status=%d content=%q", response.StatusCode, downloaded)
	}
	if response.Header.Get("X-Content-Hash") != ContentHash(content) || response.Header.Get("X-Copy-ID") != "cpy-000001" {
		t.Fatalf("unexpected content headers: hash=%s copy=%s", response.Header.Get("X-Content-Hash"), response.Header.Get("X-Copy-ID"))
	}

	status, body = doJSONRequest(t, client, http.MethodDelete, baseURL+"/v1/copies/cpy-000003?reason=http-test", nil)
	if status != http.StatusOK {
		t.Fatalf("delete copy status=%d body=%s", status, body)
	}
	deletedResponse, err := client.Get(baseURL + "/v1/copies/cpy-000003/content")
	if err != nil {
		t.Fatal(err)
	}
	defer deletedResponse.Body.Close()
	if deletedResponse.StatusCode != http.StatusConflict {
		t.Fatalf("deleted copy download expected 409, got %d", deletedResponse.StatusCode)
	}
	otherResponse, err := client.Get(baseURL + "/v1/copies/cpy-000002/content")
	if err != nil {
		t.Fatal(err)
	}
	defer otherResponse.Body.Close()
	downloaded, err = io.ReadAll(otherResponse.Body)
	if err != nil {
		t.Fatal(err)
	}
	if otherResponse.StatusCode != http.StatusOK || !bytes.Equal(downloaded, content) {
		t.Fatalf("other copy download failed status=%d body=%q", otherResponse.StatusCode, downloaded)
	}

	status, body = doJSONRequest(t, client, http.MethodPost, baseURL+"/v1/tasks/http-task/status", map[string]string{
		"status": TaskCompleted, "reason": "http test done",
	})
	if status != http.StatusOK {
		t.Fatalf("complete task status=%d body=%s", status, body)
	}
	status, body = doJSONRequest(t, client, http.MethodPost, baseURL+"/v1/cleanups", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("cleanup status=%d body=%s", status, body)
	}
	var cleanup CleanupRecord
	if err := json.Unmarshal(body, &cleanup); err != nil {
		t.Fatal(err)
	}
	if cleanup.RemovedCopies != 1 || cleanup.RetainedCopies != 1 {
		t.Fatalf("unexpected cleanup result: %+v", cleanup)
	}

	status, body = doJSONRequest(t, client, http.MethodPost, baseURL+"/v1/tasks", map[string]string{})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid task expected 400, got %d body=%s", status, body)
	}
	status, body = doJSONRequest(t, client, http.MethodGet, baseURL+"/v1/attachments/missing", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing attachment expected 404, got %d body=%s", status, body)
	}
}

func TestHTTPMultipartUpload(t *testing.T) {
	service, _ := newTestService(t, &fakeUploader{})
	testServer := httptest.NewServer(NewHTTPServer(service).Handler())
	defer testServer.Close()
	client := testServer.Client()

	status, body := doJSONRequest(t, client, http.MethodPost, testServer.URL+"/v1/tasks", map[string]string{
		"id": "multipart-task", "version": "v1", "uploader": "multipart-agent",
	})
	if status != http.StatusCreated {
		t.Fatalf("create multipart task status=%d body=%s", status, body)
	}

	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)
	_ = writer.WriteField("task_id", "multipart-task")
	_ = writer.WriteField("task_version", "v1")
	_ = writer.WriteField("uploader", "multipart-agent")
	_ = writer.WriteField("attempt", "1")
	fileWriter, err := writer.CreateFormFile("file", "multipart-report.txt")
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("multipart attachment bytes")
	if _, err := fileWriter.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request, err := http.NewRequest(http.MethodPost, testServer.URL+"/v1/attachments", &requestBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	uploadBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("multipart upload status=%d body=%s", response.StatusCode, uploadBody)
	}
	var output UploadOutput
	if err := json.Unmarshal(uploadBody, &output); err != nil {
		t.Fatal(err)
	}
	if output.Record.Filename != "multipart-report.txt" || output.Record.MediaType == "" {
		t.Fatalf("multipart metadata not preserved: %+v", output.Record)
	}
}

func doJSONRequest(t *testing.T, client *http.Client, method, url string, payload any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}
