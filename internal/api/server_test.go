package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"vectormigrate/internal/migrate"
)

func testMockPath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"../../mock/vectors.json", "mock/vectors.json"} {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	t.Skip("mock fixture missing")
	return ""
}

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	orch, err := migrate.New(migrate.Config{
		MockPath:      testMockPath(t),
		DataDir:       dir,
		Seed:          40052,
		BatchSize:     2,
		WindowSeconds: 1800,
	})
	if err != nil {
		t.Fatalf("orch: %v", err)
	}
	srv := httptest.NewServer(New(orch).Handler())
	t.Cleanup(srv.Close)
	return srv, dir
}

func doJSON(t *testing.T, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(data, &decoded)
	return resp.StatusCode, decoded
}

func TestHealthAndCompare(t *testing.T) {
	srv, _ := newTestServer(t)
	status, health := doJSON(t, "GET", srv.URL+"/api/health", nil)
	if status != 200 || health["activeVersion"] != "v1" {
		t.Fatalf("health = %d %v", status, health)
	}
	status, cmp := doJSON(t, "GET", srv.URL+"/api/index/compare", nil)
	if status != 200 {
		t.Fatalf("compare status=%d", status)
	}
	old := cmp["old"].(map[string]any)
	new := cmp["new"].(map[string]any)
	if old["totalCapacity"].(float64) != 120 || new["totalCapacity"].(float64) != 24576 {
		t.Fatalf("capacity mismatch old=%v new=%v", old["totalCapacity"], new["totalCapacity"])
	}
	inv := cmp["mockInventory"].(map[string]any)
	dims := inv["dimensions"].([]any)
	if len(dims) != 4 {
		t.Fatalf("expected 4 dimension groups, got %d", len(dims))
	}
}

func TestHTTPLifecycleGuardsAndBinding(t *testing.T) {
	srv, _ := newTestServer(t)

	if status, plan := doJSON(t, "POST", srv.URL+"/api/migration/plan", map[string]any{
		"batchSize": 2, "failShards": []string{"shard-2"}, "windowSeconds": 1800,
	}); status != 200 || plan["batchCount"].(float64) != 3 {
		t.Fatalf("plan failed status=%d body=%v", status, plan)
	}
	status, run := doJSON(t, "POST", srv.URL+"/api/migration/run", nil)
	if status != 200 {
		t.Fatalf("run status=%d", status)
	}
	counts := run["counts"].(map[string]any)
	if counts["shardsFailed"].(float64) != 1 || counts["shardsMigrated"].(float64) != 5 {
		t.Fatalf("partial counts wrong: %v", counts)
	}

	status, q := doJSON(t, "POST", srv.URL+"/api/query", map[string]any{"queryId": "q-old-d8-01", "topK": 3})
	if status != 200 || q["activeVersion"] != "v1" || q["snapshotBound"] != true {
		t.Fatalf("v1 query failed status=%d q=%v", status, q)
	}
	snap := q["sourceSnapshot"].(map[string]any)
	if snap["id"] != "snap-old-d8" || len(snap["fileSha256"].(string)) != 64 {
		t.Fatalf("snapshot binding wrong: %v", snap)
	}

	status, rejected := doJSON(t, "POST", srv.URL+"/api/query", map[string]any{"queryId": "q-new-d32-01"})
	if status != 400 || rejected["errorCode"] != "dimension_mismatch" || rejected["activeVersion"] != "v1" {
		t.Fatalf("cross-dim query should be 400 mismatch on v1: status=%d body=%v", status, rejected)
	}

	status, cutErr := doJSON(t, "POST", srv.URL+"/api/migration/cutover", map[string]any{"reason": "test"})
	if status != 409 {
		t.Fatalf("cutover during partial failure should be 409, got %d %v", status, cutErr)
	}
	errBody := cutErr["error"].(map[string]any)
	if errBody["code"] != "migration_not_complete" {
		t.Fatalf("unexpected error body: %v", cutErr)
	}

	if status, retry := doJSON(t, "POST", srv.URL+"/api/migration/retry", nil); status != 200 {
		t.Fatalf("retry status=%d", status)
	} else {
		rc := retry["counts"].(map[string]any)
		if rc["shardsFailed"].(float64) != 0 || rc["shardsMigrated"].(float64) != 6 {
			t.Fatalf("retry counts wrong: %v", rc)
		}
	}

	status, cut := doJSON(t, "POST", srv.URL+"/api/migration/cutover", map[string]any{"reason": "ok"})
	if status != 200 || cut["activeVersion"] != "v2" {
		t.Fatalf("cutover failed status=%d body=%v", status, cut)
	}
	status, q2 := doJSON(t, "POST", srv.URL+"/api/query", map[string]any{"queryId": "q-new-d32-01"})
	if status != 200 || q2["activeVersion"] != "v2" {
		t.Fatalf("v2 query failed status=%d", status)
	}
	if q2["sourceSnapshot"].(map[string]any)["id"] != "snap-new-d32" {
		t.Fatal("v2 result not bound to new snapshot")
	}

	status, rb := doJSON(t, "POST", srv.URL+"/api/migration/rollback", map[string]any{"reason": "drill"})
	if status != 200 || rb["activeVersion"] != "v1" {
		t.Fatalf("rollback failed status=%d body=%v", status, rb)
	}

	status, state := doJSON(t, "GET", srv.URL+"/api/migration/state", nil)
	if status != 200 || len(state["rollbackPoints"].([]any)) != 6 {
		t.Fatalf("state wrong status=%d", status)
	}
}

func TestLifecycleEndpointAndArtifactFiles(t *testing.T) {
	srv, dir := newTestServer(t)
	status, report := doJSON(t, "POST", srv.URL+"/api/simulation/lifecycle", map[string]any{"repetitions": 4})
	if status != 200 || report["ok"] != true {
		t.Fatalf("lifecycle endpoint failed status=%d report=%v", status, report)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/artifacts/migration-report.json", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("static artifact status=%d", resp.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["uid"] != "4-0052" {
		t.Fatalf("report uid wrong: %v", doc["uid"])
	}
	if _, err := os.Stat(filepath.Join(dir, "migration-report.json")); err != nil {
		t.Fatalf("report not persisted to data dir: %v", err)
	}
}

func TestUnknownIndexVersion(t *testing.T) {
	srv, _ := newTestServer(t)
	status, body := doJSON(t, "GET", srv.URL+"/api/index/xyz", nil)
	if status != 404 || body["error"].(map[string]any)["code"] != "unknown_version" {
		t.Fatalf("unknown version should 404: %d %v", status, body)
	}
}

func TestWorkloadEndpointAggregatesLatency(t *testing.T) {
	srv, dir := newTestServer(t)
	status, report := doJSON(t, "POST", srv.URL+"/api/query/workload", map[string]any{"repetitions": 4})
	if status != 200 {
		t.Fatalf("workload status=%d body=%v", status, report)
	}
	groups := report["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("expected one active-phase group, got %d", len(groups))
	}
	results := report["results"].([]any)
	rejected := report["rejected"].([]any)
	if len(results) != 2 || len(rejected) != 4 {
		t.Fatalf("against active v1 expect 2 dim-8 matches and 4 dimension rejections, got %d/%d", len(results), len(rejected))
	}
	if _, err := os.Stat(filepath.Join(dir, "query-latency.json")); err != nil {
		t.Fatalf("latency artifact not written: %v", err)
	}
}
