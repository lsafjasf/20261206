package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"covergrid/internal/delivery"
	"covergrid/internal/domain"
	"covergrid/internal/service"
	"covergrid/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	deliverer, err := delivery.New(filepath.Join(dir, "artifacts"))
	if err != nil {
		t.Fatalf("deliverer: %v", err)
	}
	t.Cleanup(func() { _ = deliverer.Close() })
	baseTime := time.Date(2026, 1, 6, 8, 0, 0, 0, time.UTC)
	svc := service.New(st, deliverer, baseTime)
	server := httptest.NewServer(New(svc))
	t.Cleanup(server.Close)
	return server, svc
}

func doJSON(t *testing.T, method, url string, body any, role string) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http: %v", err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.StatusCode, decoded
}

func TestIngestQueryAndFilter(t *testing.T) {
	server, _ := newTestServer(t)

	status, body := doJSON(t, http.MethodPost, server.URL+"/api/runs", nil, "")
	if status != http.StatusCreated || body["runId"] != "run-0001" {
		t.Fatalf("ingest status=%d body=%v", status, body)
	}

	status, coverage := doJSON(t, http.MethodGet, server.URL+"/api/runs/run-0001/coverage?gapOnly=true", nil, "")
	if status != http.StatusOK {
		t.Fatalf("query status=%d", status)
	}
	totals, _ := coverage["totals"].(map[string]any)
	if int(coverage["matchedCells"].(float64)) != int(totals["gapCells"].(float64)) {
		t.Fatalf("gapOnly result does not match totals: %v", coverage)
	}
	cells, _ := coverage["cells"].([]any)
	if len(cells) == 0 {
		t.Fatalf("expected gap cells")
	}
	first, _ := cells[0].(map[string]any)
	if _, ok := first["checks"]; !ok {
		t.Fatalf("verification records missing from query output")
	}

	status, bad := doJSON(t, http.MethodGet, server.URL+"/api/runs/run-0001/coverage?language=klingon", nil, "")
	if status != http.StatusBadRequest || bad["error"] == nil {
		t.Fatalf("bad filter should be rejected, got %d %v", status, bad)
	}
}

func TestComparisonRejectsLegacyVersion(t *testing.T) {
	server, svc := newTestServer(t)
	for range 2 {
		if _, _, err := svc.IngestRun(); err != nil {
			t.Fatalf("ingest: %v", err)
		}
	}

	// 手工把第一轮快照降级为旧 schema，模拟不可比较的历史产物。
	old, err := svc.GetSnapshot("run-0001")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	old.SchemaVersion = "covergrid/v1"

	status, body := doJSON(t, http.MethodGet,
		server.URL+"/api/comparison?base=run-0001&target=run-0002", nil, "")
	if status != http.StatusConflict || body["error"] == nil {
		t.Fatalf("legacy comparison status=%d body=%v", status, body)
	}

	old.SchemaVersion = domain.SchemaVersion
	status, ok := doJSON(t, http.MethodGet,
		server.URL+"/api/comparison?base=run-0001&target=run-0002", nil, "")
	if status != http.StatusOK || ok["schemaVersion"] != domain.SchemaVersion {
		t.Fatalf("same-version comparison failed: %d %v", status, ok)
	}
}

func TestDeliveryRoleEnforcementOverHTTP(t *testing.T) {
	server, _ := newTestServer(t)
	doJSON(t, http.MethodPost, server.URL+"/api/runs", nil, "")

	reqBody := map[string]string{"kind": string(domain.ArtifactSnapshot)}
	status, denied := doJSON(t, http.MethodPost,
		server.URL+"/api/runs/run-0001/deliveries", reqBody, "reader")
	if status != http.StatusForbidden || denied["status"] != string(domain.DeliveryDenied) {
		t.Fatalf("reader delivery: status=%d body=%v", status, denied)
	}

	status, delivered := doJSON(t, http.MethodPost,
		server.URL+"/api/runs/run-0001/deliveries", reqBody, "owner")
	if status != http.StatusCreated || delivered["status"] != string(domain.DeliveryDelivered) {
		t.Fatalf("owner delivery: status=%d body=%v", status, delivered)
	}

	status, list := doJSON(t, http.MethodGet, server.URL+"/api/deliveries", nil, "")
	if status != http.StatusOK {
		t.Fatalf("list deliveries: %d", status)
	}
	records, _ := list["deliveries"].([]any)
	if len(records) != 2 {
		t.Fatalf("denied and delivered records must both be retained, got %d", len(records))
	}

	artifact := delivery.ArtifactFileName("run-0001", domain.ArtifactSnapshot)
	resp, err := http.Get(server.URL + "/api/artifacts/" + artifact)
	if err != nil {
		t.Fatalf("get artifact: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("artifact fetch status=%d", resp.StatusCode)
	}
}

func TestPlanAndLatestEndpoints(t *testing.T) {
	server, _ := newTestServer(t)
	doJSON(t, http.MethodPost, server.URL+"/api/runs", nil, "")

	status, plan := doJSON(t, http.MethodPost, server.URL+"/api/runs/run-0001/plan", nil, "")
	if status != http.StatusCreated || plan["nextRunId"] != "run-0002" {
		t.Fatalf("create plan: %d %v", status, plan)
	}

	status, latest := doJSON(t, http.MethodGet, server.URL+"/api/coverage/latest?chronicOnly=true", nil, "")
	if status != http.StatusOK {
		t.Fatalf("latest coverage: %d", status)
	}
	if latest["runId"] != "run-0001" {
		t.Fatalf("latest run id = %v", latest["runId"])
	}
}
