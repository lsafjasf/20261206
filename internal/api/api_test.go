package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"dedupcluster/internal/api"
	"dedupcluster/internal/cluster"
	"dedupcluster/internal/rewrite"
	"dedupcluster/internal/store"
)

type testEnv struct {
	t      *testing.T
	dir    string
	server *httptest.Server
	svc    *cluster.Service
	mock   *rewrite.Mock
	client *http.Client
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	mock, err := rewrite.New(st)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := cluster.New(st)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(svc, mock).Handler())
	t.Cleanup(srv.Close)
	return &testEnv{t: t, dir: dir, server: srv, svc: svc, mock: mock, client: &http.Client{Timeout: 5 * time.Second}}
}

func (e *testEnv) do(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (e *testEnv) doRaw(method, path, raw string) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.server.URL+path, bytes.NewReader([]byte(raw)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return resp.StatusCode, out
}

func TestHealthAndDashboard(t *testing.T) {
	e := newEnv(t)
	if code, body := e.do("GET", "/healthz", nil); code != 200 || body["ok"] != true {
		t.Fatalf("health = %d %v", code, body)
	}
	resp, err := e.client.Get(e.server.URL + "/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !bytes.Contains(raw, []byte("重复簇受理服务")) {
		limit := 120
		if len(raw) < limit {
			limit = len(raw)
		}
		t.Fatalf("dashboard status=%d body head=%s", resp.StatusCode, string(raw[:limit]))
	}
}

func TestBatchIntakeClustersVariantsAndSplitOverHTTP(t *testing.T) {
	e := newEnv(t)
	code, body := e.do("POST", "/v1/intake/samples", map[string]any{
		"samples": []map[string]any{
			{"id": "h1", "text": "如何重置账户密码？", "lang": "zh", "perms": []string{"account:read"},
				"source": map[string]any{"kind": "dataset", "ref": "zh"}},
			{"id": "h2", "text": "怎么重置账户密码？", "lang": "zh", "perms": []string{"account:read"},
				"source": map[string]any{"kind": "manual"}},
			{"id": "h3", "text": "How do I reset my account password?", "lang": "en", "perms": []string{"account:read"},
				"source": map[string]any{"kind": "mock_rewrite", "ref": "mock", "parentId": "h1"}},
		},
	})
	if code != 200 {
		t.Fatalf("batch intake status=%d body=%v", code, body)
	}
	if body["accepted"].(float64) != 3 {
		t.Fatalf("accepted = %v", body["accepted"])
	}
	affected := body["affectedClusterIds"].([]any)
	if len(affected) != 1 {
		t.Fatalf("all three should form one affected cluster, got %v", affected)
	}
	cid := affected[0].(string)

	code, clustersBody := e.do("GET", "/v1/clusters", nil)
	if code != 200 || clustersBody["count"].(float64) != 1 {
		t.Fatalf("clusters = %d %v", code, clustersBody)
	}
	code, evalBody := e.do("GET", "/v1/eval-set", nil)
	if code != 200 || evalBody["count"].(float64) != 2 {
		t.Fatalf("eval set should keep zh+en reps: %d %v", code, evalBody)
	}
	_, mapBody := e.do("GET", "/v1/mapping", nil)
	mappings := mapBody["mappings"].([]any)
	byID := map[string]map[string]any{}
	for _, m := range mappings {
		mm := m.(map[string]any)
		byID[mm["sampleId"].(string)] = mm
	}
	if byID["h2"]["disposition"] != "excluded" || byID["h2"]["reason"] != "near_semantic_fingerprint" {
		t.Fatalf("h2 mapping wrong: %+v", byID["h2"])
	}
	if byID["h3"]["disposition"] != "retained_variant" {
		t.Fatalf("h3 must be retained variant: %+v", byID["h3"])
	}
	_, statsBody := e.do("GET", "/v1/stats", nil)
	st := statsBody
	if st["samplesTotal"].(float64) != 3 || st["excludedTotal"].(float64) != 1 || st["retainedTotal"].(float64) != 2 {
		t.Fatalf("stats wrong: %+v", st)
	}

	code, decBody := e.do("POST", fmt.Sprintf("/v1/clusters/%s/decision", cid),
		map[string]any{"actor": "http-op", "action": "split_variants"})
	if code != 200 {
		t.Fatalf("split decision = %d %v", code, decBody)
	}
	created := decBody["createdClusters"].([]any)
	if len(created) != 1 {
		t.Fatalf("created clusters = %d", len(created))
	}
	_, evalAfter := e.do("GET", "/v1/eval-set", nil)
	if evalAfter["count"].(float64) != 2 {
		t.Fatalf("eval set after split = %v want 2", evalAfter["count"])
	}
	code, statusJSON := e.do("GET", "/v1/status.json", nil)
	if code != 200 || statusJSON["stats"].(map[string]any)["clustersTotal"].(float64) != 2 {
		t.Fatalf("status.json wrong: %d %v", code, statusJSON)
	}
}

func TestRewriteIntakePreservesDiffScopeStatusAndSource(t *testing.T) {
	e := newEnv(t)
	if code, b := e.do("POST", "/v1/intake/sample", map[string]any{
		"id": "rw-parent", "text": "请帮我查询订单 10086 的物流状态", "lang": "zh",
		"perms": []string{"order:read"}, "source": map[string]any{"kind": "manual"},
	}); code != 200 {
		t.Fatalf("parent intake: %d %v", code, b)
	}

	code, langBody := e.do("POST", "/v1/intake/rewrite", map[string]any{
		"sampleId": "rw-parent", "behavior": "lang_shift", "agentId": "demo-agent",
	})
	if code != 200 {
		t.Fatalf("lang rewrite intake: %d %v", code, langBody)
	}
	rw := langBody["rewrite"].(map[string]any)
	if rw["status"] != "ready" || rw["rewrittenLang"] != "en" {
		t.Fatalf("lang rewrite record wrong: %+v", rw)
	}
	scope := rw["diffScope"].(map[string]any)
	if scope["langChanged"] != true {
		t.Fatalf("langChanged not recorded: %+v", scope)
	}
	src := rw["source"].(map[string]any)
	if src["parentId"] != "rw-parent" || src["agentId"] != "demo-agent" || src["kind"] != "mock_rewrite" {
		t.Fatalf("source lineage wrong: %+v", src)
	}
	intake := langBody["intake"].(map[string]any)
	cluster := intake["cluster"].(map[string]any)
	if len(cluster["groups"].([]any)) != 2 {
		t.Fatalf("lang variant should add a second group: %+v", cluster["groups"])
	}

	code, permBody := e.do("POST", "/v1/intake/rewrite", map[string]any{
		"sampleId": "rw-parent", "behavior": "perm_shift",
	})
	if code != 200 {
		t.Fatalf("perm rewrite intake: %d %v", code, permBody)
	}
	pscope := permBody["rewrite"].(map[string]any)["diffScope"].(map[string]any)
	if pscope["permsChanged"] != true || pscope["textChanged"] != false {
		t.Fatalf("permission-only scope wrong: %+v", pscope)
	}
	added := pscope["addedPerms"].([]any)
	if len(added) != 1 || added[0] != "order:write" {
		t.Fatalf("addedPerms = %v want [order:write]", added)
	}
	pcluster := permBody["intake"].(map[string]any)["cluster"].(map[string]any)
	if len(pcluster["groups"].([]any)) != 3 {
		t.Fatalf("perm variant should add third group: %+v", pcluster["groups"])
	}

	_, listBody := e.do("GET", "/v1/mock/rewrites", nil)
	recs := listBody["records"].([]any)
	if len(recs) != 2 {
		t.Fatalf("rewrite ledger = %d records want 2", len(recs))
	}

	code, failBody := e.do("POST", "/v1/mock/rewrite", map[string]any{"text": "anything", "behavior": "fail"})
	if code != 200 || failBody["status"] != "failed" || failBody["failureReason"] == "" {
		t.Fatalf("mock fail record wrong: %d %v", code, failBody)
	}
	code, failIntake := e.do("POST", "/v1/intake/rewrite", map[string]any{
		"sampleId": "rw-parent", "behavior": "fail",
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("failed rewrite intake expected 422, got %d body=%v", code, failIntake)
	}
	_, statsBody := e.do("GET", "/v1/stats", nil)
	if statsBody["rewritesTotal"].(float64) != 4 {
		t.Fatalf("rewritesTotal = %v want 4 (2 ready + 2 failed records)", statsBody["rewritesTotal"])
	}
	byStatus := statsBody["rewritesByStatus"].(map[string]any)
	if byStatus["ready"].(float64) != 2 || byStatus["failed"].(float64) != 2 {
		t.Fatalf("rewrite status counts wrong: %v", byStatus)
	}
}
