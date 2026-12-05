package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/httpapi"
	"deprecatedapi/internal/service"
	"deprecatedapi/internal/store"
)

func newTestHTTPServer(t *testing.T) *httptest.Server {
	t.Helper()
	root := filepath.Join("..", "..", "mockdata")
	repositoryCatalog, err := catalog.Load(filepath.Join(root, "repositories.json"))
	if err != nil {
		t.Fatal(err)
	}
	loader, err := callsnapshot.Load(filepath.Join(root, "callers.json"), root)
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(repositoryCatalog, loader, store.New(t.TempDir()))
	if err := svc.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(svc))
	t.Cleanup(server.Close)
	return server
}

func TestHealthAndGroupingHTTP(t *testing.T) {
	server := newTestHTTPServer(t)
	response, err := http.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", response.StatusCode)
	}
	var health struct {
		Status string `json:"status"`
		Groups int    `json:"groups"`
	}
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health.Status != "ok" || health.Groups != 5 {
		t.Fatalf("unexpected health: %+v", health)
	}

	response, err = http.Get(server.URL + "/api/v1/call-sites?language=go")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var callSites struct {
		CallSites []struct {
			Suggestion struct {
				Automatic bool `json:"automatic"`
			} `json:"suggestion"`
		} `json:"callSites"`
	}
	if err := json.NewDecoder(response.Body).Decode(&callSites); err != nil {
		t.Fatal(err)
	}
	manualSeen := false
	for _, callSite := range callSites.CallSites {
		if !callSite.Suggestion.Automatic {
			manualSeen = true
		}
	}
	if !manualSeen {
		t.Fatal("unknown timeout_ms argument was not flagged through the HTTP API")
	}
}

func TestUpgradeHTTPRevokesOnlyCorrespondingReminders(t *testing.T) {
	server := newTestHTTPServer(t)
	body := bytes.NewBufferString(`{"toVersion":"1.1.0","actor":"release-bot"}`)
	response, err := http.Post(server.URL+"/api/v1/callers/payments-service/upgrade",
		"application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("upgrade status = %d: %s", response.StatusCode, data)
	}
	var result struct {
		Revoked  []string `json:"revokedReminderIds"`
		Retained []string `json:"retainedReminderIds"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if len(result.Revoked) != 1 || len(result.Retained) != 3 {
		t.Fatalf("revoked/retained = %d/%d, want 1/3", len(result.Revoked), len(result.Retained))
	}
}
