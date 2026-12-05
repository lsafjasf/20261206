package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reviewgate/internal/gate"
	"reviewgate/internal/httpapi"
	"reviewgate/internal/model"
	"reviewgate/internal/seed"
)

func newTestServer(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	data := seed.Demo()
	at := time.Date(2026, 12, 5, 19, 12, 34, 720624869, time.UTC)
	svc := gate.New(gate.Config{
		Rubric:      data.Rubric,
		Calibration: data.Calibration,
		Versions:    data.Versions,
		Samples:     data.Samples,
		Evaluator:   data.Evaluator,
		Now:         func() time.Time { return at },
	})
	return httptest.NewServer(httpapi.New(svc, dir).Handler())
}

func request(t *testing.T, server *httptest.Server, method, path string, body any, out any) int {
	t.Helper()
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, server.URL+path, payload)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil && resp.StatusCode < 400 {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func TestShadowRunAndTraceabilityEndpoints(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	defer server.Close()

	var created struct {
		Run           model.ShadowRun     `json:"run"`
		ReviewQueue   model.ReviewQueue   `json:"review_queue"`
		RollbackPoint model.RollbackPoint `json:"rollback_point"`
		Event         model.Event         `json:"event"`
	}
	status := request(t, server, http.MethodPost, "/api/shadow-runs", map[string]string{
		"base_version_id":      "baseline-1",
		"candidate_version_id": "candidate-1",
		"actor":                "api-test",
	}, &created)
	if status != http.StatusCreated {
		t.Fatalf("shadow status = %d", status)
	}
	if created.Run.Summary.UnexplainedFlips != 2 || len(created.ReviewQueue.Reviews) != 2 {
		t.Fatalf("created = %+v queue=%+v", created.Run.Summary, created.ReviewQueue)
	}

	var receipts struct {
		Receipts []model.Receipt `json:"receipts"`
	}
	status = request(t, server, http.MethodGet, "/api/receipts?run_id="+created.Run.ID, nil, &receipts)
	if status != http.StatusOK || len(receipts.Receipts) != 5 {
		t.Fatalf("receipts status=%d count=%d", status, len(receipts.Receipts))
	}
	for _, receipt := range receipts.Receipts {
		if receipt.Baseline.Rationale == "" || receipt.Candidate.Rationale == "" {
			t.Fatalf("receipt %s lacks both rationales", receipt.SampleID)
		}
	}

	var reviews struct {
		Reviews []model.Review `json:"reviews"`
	}
	status = request(t, server, http.MethodGet, "/api/reviews", nil, &reviews)
	if status != http.StatusOK || len(reviews.Reviews) != 2 {
		t.Fatalf("reviews status=%d count=%d", status, len(reviews.Reviews))
	}
}

func TestActivationRejectedForShadowCandidate(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	defer server.Close()
	var body map[string]any
	status := request(t, server, http.MethodPost, "/api/versions/candidate-1/activate", map[string]string{"actor": "tester"}, &body)
	if status != http.StatusConflict {
		t.Fatalf("status = %d body=%v", status, body)
	}
	if errText, _ := body["error"].(string); errText == "" {
		t.Fatalf("missing conflict reason: %v", body)
	}
}

func TestRegisteredVersionIsForcedIntoShadow(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	defer server.Close()
	var created model.PromptVersion
	status := request(t, server, http.MethodPost, "/api/versions", map[string]any{
		"id":        "candidate-new",
		"name":      "New shadow prompt",
		"rubric_id": "support-quality-v1",
		"instructions": []map[string]string{
			{"id": "scope", "text": "Use only supplied policy."},
		},
		"examples":      []map[string]any{},
		"output_schema": map[string]any{"type": "object"},
	}, &created)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d", status)
	}
	if created.Status != model.StatusShadow {
		t.Fatalf("created status = %s", created.Status)
	}
	var rejected map[string]any
	status = request(t, server, http.MethodPost, "/api/versions", map[string]any{
		"id": "candidate-active", "status": model.StatusActive,
	}, &rejected)
	if status != http.StatusConflict {
		t.Fatalf("active create status = %d", status)
	}
}

func TestArchiveEndpointHonorsRole(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	defer server.Close()

	var archive model.Archive
	status := request(t, server, http.MethodPost, "/api/archive", map[string]string{
		"actor": "api-test", "role": "owner",
	}, &archive)
	if status != http.StatusOK {
		t.Fatalf("archive status = %d", status)
	}
	if archive.Access.FileMode != "0600" {
		t.Fatalf("access = %+v", archive.Access)
	}
	info, err := os.Stat(filepath.Join(dir, "archive.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %04o", info.Mode().Perm())
	}

	var errBody map[string]any
	status = request(t, server, http.MethodPost, "/api/archive", map[string]string{
		"actor": "intruder", "role": "intruder",
	}, &errBody)
	if status != http.StatusForbidden {
		t.Fatalf("unknown role status = %d", status)
	}
}
