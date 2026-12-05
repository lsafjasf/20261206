package warmup

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPPlanExecuteAndReconcile(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mockPath := writeTestMock(t)
	server := httptest.NewServer(NewHandler(store, mockPath))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/plan?model_version=v1&budget=1.2")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("plan status = %d", response.StatusCode)
	}
	var plan WarmupPlan
	decodeResponse(t, response.Body, &plan)
	if plan.Source != "local_mock:test" || plan.ModelVersion != "v1" {
		t.Fatalf("plan provenance = %q / %q", plan.Source, plan.ModelVersion)
	}
	if !plan.LowBudget || plan.SelectedCount == 0 {
		t.Fatalf("plan budget mode = %v, selected = %d", plan.LowBudget, plan.SelectedCount)
	}
	for _, query := range plan.Queries {
		if query.Source == "" || query.EstimatedBenefit <= 0 || query.EstimatedCost <= 0 {
			t.Fatalf("query output missing source/benefit/cost: %+v", query)
		}
	}

	body := []byte(`{"run_id":"http-run","model_version":"v1","budget":1.2}`)
	response, err = http.Post(server.URL+"/api/warmup", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("warmup status = %d: %s", response.StatusCode, readAll(t, response.Body))
	}
	var executed executeResponse
	decodeResponse(t, response.Body, &executed)
	if executed.RunID != "http-run" || len(executed.Batch.Selected) == 0 {
		t.Fatalf("execution response = %+v", executed)
	}

	manual := []byte(`{
	  "run_id":"http-run","model_version":"v1","budget":1.2,
	  "selected":["hot","medium"]
	}`)
	response, err = http.Post(server.URL+"/api/manual-decisions", "application/json", bytes.NewReader(manual))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("manual status = %d: %s", response.StatusCode, readAll(t, response.Body))
	}

	response, err = http.Get(server.URL + "/api/reconcile?run_id=http-run")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var reconciled Reconciliation
	decodeResponse(t, response.Body, &reconciled)
	if reconciled.RunID != "http-run" || reconciled.Status == "matched" {
		t.Fatalf("reconciliation = %+v", reconciled)
	}
}

func writeTestMock(t *testing.T) string {
	t.Helper()
	snapshot := sampleSnapshot()
	document := map[string]any{
		"source":        snapshot.Source,
		"window_hours":  snapshot.WindowHours,
		"model_version": "v1",
		"records":       snapshot.Records,
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "access.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func decodeResponse(t *testing.T, reader io.Reader, target any) {
	t.Helper()
	if err := json.NewDecoder(reader).Decode(target); err != nil {
		t.Fatal(err)
	}
}

func readAll(t *testing.T, reader io.Reader) string {
	t.Helper()
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
