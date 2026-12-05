package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"riskguard/internal/pipeline"
	"riskguard/internal/store"
)

func newTestServer() *Server {
	archive := store.New()
	return New(archive, pipeline.NewRunner(archive))
}

func TestHealth(t *testing.T) {
	srv := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestEvaluateEndpoint_RetainsBatchesAndSnapshots(t *testing.T) {
	srv := newTestServer()
	body := bytes.NewBufferString(`{"seed":11,"variantsPerGroup":3,"includeAdversary":true,"snapshotDir":"` + t.TempDir() + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/evaluate", body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}

	var response struct {
		Report pipeline.Report `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Report.Versions) != 2 || response.Report.RequestCount == 0 {
		t.Fatalf("unexpected report: %+v", response.Report)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/v1/batches", nil)
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list batches status = %d", listRec.Code)
	}
	var listed struct {
		Batches []map[string]any `json:"batches"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Batches) != 2 {
		t.Fatalf("want 2 retained batches, got %d", len(listed.Batches))
	}

	batchID := response.Report.Versions[0].BatchID
	getReq := httptest.NewRequest(http.MethodGet, "/v1/batches/"+batchID, nil)
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get batch status = %d", getRec.Code)
	}
}

func TestMockEndpoint_IncludesVersionStatusPermission(t *testing.T) {
	srv := newTestServer()
	body := bytes.NewBufferString(`{"seed":3,"variantsPerGroup":2,"includeAdversary":true}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/requests/mock", body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var response mockResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Count == 0 || response.Count != len(response.Requests) {
		t.Fatalf("mock count mismatch: %+v", response)
	}
	for _, request := range response.Requests {
		if request.Permission == "" || request.RiskType == "" || request.GroupID == "" {
			t.Fatalf("mock request lost required metadata: %+v", request)
		}
	}
}

func TestEvaluateEndpoint_RejectsMalformedJSON(t *testing.T) {
	srv := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/v1/evaluate", bytes.NewBufferString("{not json"))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestGetBatch_UnknownReturnsNotFound(t *testing.T) {
	srv := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/v1/batches/does-not-exist", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
