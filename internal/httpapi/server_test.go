package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"regionpolicy/internal/archive"
	"regionpolicy/internal/domain"
	"regionpolicy/internal/engine"
	"regionpolicy/internal/httpapi"
	"regionpolicy/internal/mock"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	policy, err := mock.LoadPolicy(filepath.Join("..", "..", "mockdata", "policies.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := archive.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	service := engine.New(policy, store, engine.WithClock(func() time.Time { return fixed }))
	if err := service.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(service, log.New(io.Discard, "", 0)).Handler())
	t.Cleanup(server.Close)
	return server
}

func requestJSON(t *testing.T, server *httptest.Server, method, path string, body any, target any) int {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if target != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, target); err != nil {
			t.Fatalf("decode %s %s: %v\nbody=%s", method, path, err, raw)
		}
	}
	return response.StatusCode
}

func TestHealthScopesAndRetrieve(t *testing.T) {
	server := newTestServer(t)
	var health map[string]string
	if status := requestJSON(t, server, http.MethodGet, "/healthz", nil, &health); status != http.StatusOK {
		t.Fatalf("health status = %d", status)
	}
	if health["service"] != "regionpolicy" || health["status"] != "ok" {
		t.Fatalf("health = %+v", health)
	}

	var scopesResponse struct {
		Scopes []domain.ScopeView `json:"scopes"`
	}
	if status := requestJSON(t, server, http.MethodGet, "/api/v1/policies/housing-fund-base/scopes?date=2026-12-06", nil, &scopesResponse); status != http.StatusOK {
		t.Fatalf("scopes status = %d", status)
	}
	if len(scopesResponse.Scopes) != 10 {
		t.Fatalf("scopes = %d", len(scopesResponse.Scopes))
	}

	var snapshot domain.Snapshot
	status := requestJSON(t, server, http.MethodPost, "/api/v1/retrieve", map[string]any{
		"policyId": "housing-fund-base", "date": "2026-12-06", "regions": []string{"CN-SH"},
		"question": "上海 缴存基数 上限 比例",
	}, &snapshot)
	if status != http.StatusOK {
		t.Fatalf("retrieve status = %d", status)
	}
	if snapshot.MatchedVersionIDs[0] != "sh-hpf-2026" || !containsText(snapshot.Answer, "40120") {
		t.Fatalf("snapshot = %+v answer=%s", snapshot.MatchedVersionIDs, snapshot.Answer)
	}
}

func TestCompareConflictResolveAndVersionReplacementHTTP(t *testing.T) {
	server := newTestServer(t)
	var comparison domain.Snapshot
	status := requestJSON(t, server, http.MethodPost, "/api/v1/compare", map[string]any{
		"date": "2026-12-06", "regions": []string{"CN-SH", "CN-SZ"},
		"question": "上海深圳 缴存基数 比例",
	}, &comparison)
	if status != http.StatusOK {
		t.Fatalf("compare status = %d", status)
	}
	if comparison.Comparison == nil || comparison.Comparison.Comparable {
		t.Fatalf("comparison = %+v", comparison.Comparison)
	}

	var szSnapshot domain.Snapshot
	status = requestJSON(t, server, http.MethodPost, "/api/v1/retrieve", map[string]any{
		"date": "2026-12-06", "regions": []string{"CN-SZ"}, "question": "深圳 基数 比例",
	}, &szSnapshot)
	if status != http.StatusOK {
		t.Fatalf("SZ retrieve status = %d", status)
	}

	newVersionBytes, err := os.ReadFile(filepath.Join("..", "..", "mockdata", "sz-hpf-2026-adjust.json"))
	if err != nil {
		t.Fatal(err)
	}
	var newVersion domain.Version
	if err := json.Unmarshal(newVersionBytes, &newVersion); err != nil {
		t.Fatal(err)
	}
	var added engine.AddVersionResult
	status = requestJSON(t, server, http.MethodPost, "/api/v1/policies/housing-fund-base/versions", newVersion, &added)
	if status != http.StatusCreated {
		t.Fatalf("add version status = %d", status)
	}
	wantInvalidated := map[string]bool{szSnapshot.ID: true, comparison.ID: true}
	if len(added.InvalidatedSnapshotIDs) != len(wantInvalidated) {
		t.Fatalf("invalidated = %+v, want %v", added.InvalidatedSnapshotIDs, wantInvalidated)
	}
	for _, snapshotID := range added.InvalidatedSnapshotIDs {
		if !wantInvalidated[snapshotID] {
			t.Fatalf("unexpected invalidated snapshot %s", snapshotID)
		}
	}

	var oldSnapshot domain.Snapshot
	status = requestJSON(t, server, http.MethodGet, "/api/v1/snapshots/"+szSnapshot.ID, nil, &oldSnapshot)
	if status != http.StatusOK || oldSnapshot.Validity != domain.ValidityInvalidated {
		t.Fatalf("old snapshot status=%d validity=%s", status, oldSnapshot.Validity)
	}

	conflictID := "CF-housing-fund-base-OVERLAP-gz-hpf-2026-a__gz-hpf-2026-b"
	var resolved domain.Conflict
	status = requestJSON(t, server, http.MethodPost, "/api/v1/conflicts/"+conflictID+"/resolve",
		map[string]string{"resolution": "HTTP 测试处理：以 B 版为准"}, &resolved)
	if status != http.StatusOK || resolved.Status != domain.ConflictResolved {
		t.Fatalf("resolve status=%d conflict=%+v", status, resolved)
	}

	var errorBody map[string]string
	status = requestJSON(t, server, http.MethodPost, "/api/v1/compare", map[string]any{
		"date": "2026-12-06", "regions": []string{"CN-SH"},
	}, &errorBody)
	if status != http.StatusBadRequest || errorBody["code"] != "validation_error" {
		t.Fatalf("validation error status=%d body=%+v", status, errorBody)
	}
}

func containsText(value, wanted string) bool {
	return len(value) >= len(wanted) && indexText(value, wanted) >= 0
}

func indexText(value, target string) int {
	for i := 0; i+len(target) <= len(value); i++ {
		if value[i:i+len(target)] == target {
			return i
		}
	}
	return -1
}
