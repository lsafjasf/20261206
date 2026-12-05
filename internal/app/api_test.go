package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionedAPIAndBranchRetry(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewAPI(NewService(store), nil))
	defer server.Close()

	body := `{
	  "answer": "本团队保证在 30 天内向 Acme 交付 2 个模块。",
	  "variants": ["formal", "natural"],
	  "modelVersion": "mock-1.2",
	  "failureDefinitions": [{"variant": "natural", "reason": "provider timeout"}]
	}`
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/runs", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Actor-Role", "editor")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", response.StatusCode)
	}
	var run Run
	if err := json.NewDecoder(response.Body).Decode(&run); err != nil {
		t.Fatal(err)
	}
	if run.Status != RunPartial {
		t.Fatalf("run status = %q", run.Status)
	}
	failureID := run.Baseline.FailureDefinitions[0].ID
	retryBody := `{"ignoreFailures":["` + failureID + `"]}`
	url := server.URL + "/api/v2/runs/" + run.ID + "/branches/" + run.Branches[1].ID + "/retry"
	request, _ = http.NewRequest(http.MethodPost, url, bytes.NewBufferString(retryBody))
	request.Header.Set("X-Actor-Role", "editor")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("retry status = %d", response.StatusCode)
	}
	var retried Run
	if err := json.NewDecoder(response.Body).Decode(&retried); err != nil {
		t.Fatal(err)
	}
	if retried.Baseline.ID != run.Baseline.ID || retried.Status != RunCompleted {
		t.Fatalf("baseline/status changed: %q %q", retried.Baseline.ID, retried.Status)
	}
}

func TestViewerPermissionsAndInterfaceDiff(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewAPI(NewService(store), nil))
	defer server.Close()

	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v2/runs", bytes.NewBufferString(`{"answer":"hello"}`))
	request.Header.Set("X-Actor-Role", "viewer")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer create status = %d", response.StatusCode)
	}

	response, err = http.Get(server.URL + "/api/interfaces")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var comparison InterfaceComparison
	if err := json.NewDecoder(response.Body).Decode(&comparison); err != nil {
		t.Fatal(err)
	}
	if len(comparison.Versions) != 2 || len(comparison.Diff) == 0 {
		t.Fatalf("incomplete interface comparison: %#v", comparison)
	}
}
