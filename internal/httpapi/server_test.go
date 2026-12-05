package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reviewqueue/internal/dispatch"
)

func testAPI(t *testing.T) (*httptest.Server, *dispatch.Service) {
	t.Helper()
	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	reviewers := []dispatch.Reviewer{
		{ID: "r-1", Name: "甲", Specialties: []string{"支付"}, Capacity: 2, MaxRisk: dispatch.RiskCritical, State: dispatch.ReviewerActive},
		{ID: "r-2", Name: "乙", Specialties: []string{"支付"}, Capacity: 3, MaxRisk: dispatch.RiskHigh, State: dispatch.ReviewerActive},
	}
	workloads := []dispatch.WorkloadRecord{
		{ID: "wl-1", ReviewerID: "r-1", Source: "local-mock/workloads.json", ProcessingStatus: "applied", State: "active", Capacity: 2, ActiveTasks: 0, ObservedAt: now},
		{ID: "wl-2", ReviewerID: "r-2", Source: "local-mock/workloads.json", ProcessingStatus: "applied", State: "active", Capacity: 3, ActiveTasks: 0, ObservedAt: now},
	}
	tasks := []dispatch.Task{{
		ID:                  "t-1",
		Title:               "支付复核",
		RequiredSpecialties: []string{"支付"},
		Risk:                dispatch.RiskHigh,
		State:               dispatch.TaskPending,
		Version:             1,
		CreatedAt:           now,
	}}
	archive, err := dispatch.OpenArchive(filepath.Join(t.TempDir(), "archive.json"))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	service, err := dispatch.NewService(dispatch.Seed{Reviewers: reviewers, Tasks: tasks, Workloads: workloads}, archive)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	server := httptest.NewServer(New(service).Handler())
	t.Cleanup(server.Close)
	return server, service
}

func request(t *testing.T, method, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return response
}

func decodeResponse[T any](t *testing.T, response *http.Response, wantStatus int) T {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != wantStatus {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, wantStatus, data)
	}
	var result T
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return result
}

func TestHTTPDecisionAssignmentConflictAndArchive(t *testing.T) {
	server, _ := testAPI(t)
	decision := decodeResponse[dispatch.Decision](t,
		request(t, http.MethodGet, server.URL+"/api/tasks/t-1/decision", ""), http.StatusOK)
	if len(decision.Candidates) != 2 || len(decision.AssignmentRationale) == 0 {
		t.Fatalf("decision response = %+v", decision)
	}
	for _, candidate := range decision.Candidates {
		if candidate.Queue.Source != "local-mock/workloads.json" ||
			candidate.Queue.ProcessingStatus != "applied" ||
			candidate.Queue.WorkloadState != "active" {
			t.Fatalf("queue provenance = %+v", candidate.Queue)
		}
	}

	assigned := decodeResponse[dispatch.AssignmentResult](t,
		request(t, http.MethodPost, server.URL+"/api/tasks/t-1/assign", `{"reviewerId":"r-1","actor":"qa","reason":"http test"}`),
		http.StatusOK)
	if assigned.Decision.Task.AssigneeID != "r-1" {
		t.Fatalf("assignee = %s", assigned.Decision.Task.AssigneeID)
	}
	if len(assigned.Decision.TransferTargets) != 1 || assigned.Decision.TransferTargets[0].ReviewerID != "r-2" {
		t.Fatalf("transfer targets = %+v", assigned.Decision.TransferTargets)
	}

	conflict := decodeResponse[errorResponse](t,
		request(t, http.MethodPost, server.URL+"/api/tasks/t-1/assign", `{"reviewerId":"r-2","actor":"qa"}`),
		http.StatusConflict)
	if conflict.Error.Code != "conflict" {
		t.Fatalf("conflict response = %+v", conflict)
	}

	type archivePayload struct {
		ArchiveFile string                 `json:"archiveFile"`
		Records     []dispatch.AuditRecord `json:"records"`
	}
	archive := decodeResponse[archivePayload](t,
		request(t, http.MethodGet, server.URL+"/api/archive?taskId=t-1", ""), http.StatusOK)
	if len(archive.Records) != 1 || len(archive.Records[0].LoadSnapshot.Diff) == 0 {
		t.Fatalf("archive response = %+v", archive)
	}
}

func TestHTTPBadRequestsAndNotFound(t *testing.T) {
	server, _ := testAPI(t)
	bad := decodeResponse[errorResponse](t,
		request(t, http.MethodPost, server.URL+"/api/tasks/t-1/assign", `{"reviewerId":`),
		http.StatusBadRequest)
	if bad.Error.Code != "invalid_argument" {
		t.Fatalf("bad request response = %+v", bad)
	}
	missing := decodeResponse[errorResponse](t,
		request(t, http.MethodGet, server.URL+"/api/tasks/nope", ""),
		http.StatusNotFound)
	if missing.Error.Code != "not_found" {
		t.Fatalf("not found response = %+v", missing)
	}
}

func TestHTTPWorkloadsExposeProvenance(t *testing.T) {
	server, _ := testAPI(t)
	workloads := decodeResponse[[]dispatch.WorkloadRecord](t,
		request(t, http.MethodGet, server.URL+"/api/workloads", ""), http.StatusOK)
	if len(workloads) != 2 {
		t.Fatalf("workloads = %+v", workloads)
	}
	for _, workload := range workloads {
		if workload.Source != "local-mock/workloads.json" ||
			workload.ProcessingStatus != "applied" || workload.State != "active" {
			t.Fatalf("workload provenance = %+v", workload)
		}
	}
}
