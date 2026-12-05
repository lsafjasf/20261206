package attach

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

type Uploader interface {
	Upload(ctx context.Context, request MockRequest) (*Receipt, error)
}

// MockRequest is the wire request accepted by the local mock upload gateway.
// Content is JSON-encoded as base64 by encoding/json.
type MockRequest struct {
	RequestID    string `json:"request_id"`
	AttachmentID string `json:"attachment_id"`
	StableKey    string `json:"stable_key"`
	ContentHash  string `json:"content_hash"`
	TaskID       string `json:"task_id"`
	TaskVersion  string `json:"task_version"`
	Uploader     string `json:"uploader"`
	Filename     string `json:"filename"`
	MediaType    string `json:"media_type"`
	Attempt      int    `json:"attempt"`
	RunID        string `json:"run_id"`
	Channel      string `json:"channel"`
	DelayMS      int64  `json:"delay_ms"`
	Content      []byte `json:"content"`
}

type MockRequestRecord struct {
	Request    MockRequest `json:"request"`
	ReceivedAt time.Time   `json:"received_at"`
	FinishedAt time.Time   `json:"finished_at"`
	Receipt    *Receipt    `json:"receipt,omitempty"`
}

type MockGateway struct {
	mu            sync.Mutex
	defaultDelay  time.Duration
	sourceVersion string
	records       []MockRequestRecord
	receipts      map[string]*Receipt
}

func NewMockGateway(defaultDelay time.Duration) *MockGateway {
	return &MockGateway{
		defaultDelay:  defaultDelay,
		sourceVersion: "mock-v1.0",
		receipts:      map[string]*Receipt{},
	}
}

func (g *MockGateway) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/healthz" {
		writer.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(writer, "ok")
		return
	}
	if request.URL.Path != "/mock/v1/uploads" || request.Method != http.MethodPost {
		http.Error(writer, "not found", http.StatusNotFound)
		return
	}

	var mockRequest MockRequest
	if err := json.NewDecoder(request.Body).Decode(&mockRequest); err != nil {
		http.Error(writer, "invalid JSON request", http.StatusBadRequest)
		return
	}
	receivedAt := nowUTC()
	delay := g.defaultDelay
	if mockRequest.DelayMS > 0 {
		delay = time.Duration(mockRequest.DelayMS) * time.Millisecond
	}

	// The delay is intentionally not bound to the client request context: a
	// retry client may time out while the mock still finishes and leaves a
	// late receipt that reconciliation can collect.
	time.Sleep(delay)

	receipt := newMockReceipt(mockRequest, delay, receivedAt, g.sourceVersion)
	finishedAt := nowUTC()
	receipt.Source.ReceivedAt = receivedAt
	receipt.Source.FinishedAt = finishedAt
	receipt.RespondedAt = finishedAt

	g.mu.Lock()
	g.records = append(g.records, MockRequestRecord{
		Request:    mockRequest,
		ReceivedAt: receivedAt,
		FinishedAt: finishedAt,
		Receipt:    receipt,
	})
	if mockRequest.RequestID != "" {
		g.receipts[mockRequest.RequestID] = receipt
	}
	g.mu.Unlock()

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(writer).Encode(receipt)
}

func newMockReceipt(request MockRequest, delay time.Duration, receivedAt time.Time, version string) *Receipt {
	receiptID := "rcp_" + randomSuffix(16)
	objectKey := fmt.Sprintf("mock/%s/%s/%s", request.TaskVersion, request.ContentHash, receiptID)
	originRef := "mock://" + objectKey
	requestSourceID := "mock_" + randomSuffix(16)
	return &Receipt{
		ReceiptID:   receiptID,
		RequestID:   request.RequestID,
		ObjectKey:   objectKey,
		ContentHash: request.ContentHash,
		TaskID:      request.TaskID,
		TaskVersion: request.TaskVersion,
		TaskStatus:  StatusProcessing,
		DelayMS:     delay.Milliseconds(),
		RespondedAt: receivedAt.Add(delay),
		Source: Source{
			Kind:        SourceLocalMock,
			Name:        "mock-upload-gateway",
			Version:     version,
			RequestID:   requestSourceID,
			ReceivedAt:  receivedAt,
			Uploader:    request.Uploader,
			TaskVersion: request.TaskVersion,
			Channel:     request.Channel,
			RunID:       request.RunID,
			Attempt:     request.Attempt,
			OriginRef:   originRef,
		},
		Extra: map[string]string{"mock": "local-delay", "request_id": request.RequestID},
	}
}

func (g *MockGateway) FindReceipt(requestID string) (*Receipt, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	receipt, ok := g.receipts[requestID]
	return receipt, ok
}

func (g *MockGateway) WaitForReceipt(ctx context.Context, requestID string) (*Receipt, error) {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if receipt, ok := g.FindReceipt(requestID); ok {
			return receipt, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (g *MockGateway) SnapshotRequests() []MockRequestRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := make([]MockRequestRecord, len(g.records))
	copy(result, g.records)
	return result
}

type MockServer struct {
	*httptest.Server
	Gateway *MockGateway
}

func NewMockServer(defaultDelay time.Duration) *MockServer {
	gateway := NewMockGateway(defaultDelay)
	server := httptest.NewServer(gateway)
	return &MockServer{Server: server, Gateway: gateway}
}

func (s *MockServer) BaseURL() string { return s.URL }

func (s *MockServer) Close() { s.Server.Close() }

type HTTPUploader struct {
	BaseURL       string
	Client        *http.Client
	SourceName    string
	SourceVersion string
}

func NewHTTPUploader(baseURL string) *HTTPUploader {
	return &HTTPUploader{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		Client:        &http.Client{},
		SourceName:    "http-mock-uploader",
		SourceVersion: "mock-client-v1",
	}
}

func (u *HTTPUploader) Upload(ctx context.Context, request MockRequest) (*Receipt, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("marshal mock request: %w", err)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, u.BaseURL+"/mock/v1/uploads", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if request.RequestID != "" {
		httpRequest.Header.Set("X-Request-ID", request.RequestID)
	}

	response, err := u.Client.Do(httpRequest)
	if err != nil {
		return nil, fmt.Errorf("mock upload: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read mock response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("mock upload returned %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var receipt Receipt
	if err := json.Unmarshal(responseBody, &receipt); err != nil {
		return nil, fmt.Errorf("decode mock receipt: %w", err)
	}
	return &receipt, nil
}
