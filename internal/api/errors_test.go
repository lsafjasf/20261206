package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"dedupcluster/internal/api"
	"dedupcluster/internal/cluster"
	"dedupcluster/internal/rewrite"
	"dedupcluster/internal/store"
)

func TestHTTPErrorMapping(t *testing.T) {
	e := newEnv(t)

	if code, _ := e.do("POST", "/v1/intake/sample", map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("empty sample expected 400, got %d", code)
	}
	if code, _ := e.doRaw("POST", "/v1/intake/sample", "{not json"); code != http.StatusBadRequest {
		t.Fatalf("bad json expected 400, got %d", code)
	}
	if code, _ := e.do("GET", "/v1/clusters/clu-9999", nil); code != http.StatusNotFound {
		t.Fatalf("missing cluster expected 404, got %d", code)
	}
	if code, _ := e.do("POST", "/v1/clusters/clu-9999/decision", map[string]any{"action": "confirm"}); code != http.StatusNotFound {
		t.Fatalf("decision on missing cluster expected 404, got %d", code)
	}
	if code, _ := e.do("GET", "/v1/samples/missing", nil); code != http.StatusNotFound {
		t.Fatalf("missing sample expected 404, got %d", code)
	}

	e.do("POST", "/v1/intake/sample", map[string]any{
		"id": "dup1", "text": "第一版文本", "lang": "zh", "perms": []string{"read"},
	})
	code, body := e.do("POST", "/v1/intake/sample", map[string]any{
		"id": "dup1", "text": "完全不同的第二版文本", "lang": "zh", "perms": []string{"read"},
	})
	if code != http.StatusConflict {
		t.Fatalf("same id different content expected 409, got %d body=%v", code, body)
	}

	_, r := e.do("POST", "/v1/intake/sample", map[string]any{
		"id": "err-cluster", "text": "用于决策错误测试的文本", "lang": "zh", "perms": []string{"read"},
	})
	cid := r["clusterId"].(string)
	code, body = e.do("POST", "/v1/clusters/"+cid+"/decision", map[string]any{"action": "frobnicate"})
	if code != http.StatusBadRequest {
		t.Fatalf("unknown action expected 400, got %d body=%v", code, body)
	}
	code, _ = e.do("POST", "/v1/clusters/"+cid+"/representative", map[string]any{"sampleId": "ghost"})
	if code != http.StatusNotFound {
		t.Fatalf("reassign ghost expected 404, got %d", code)
	}
}

func TestAPISurvivesRestartFromJSON(t *testing.T) {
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
	defer srv.Close()

	c := clientFor(t, srv)
	postJSON(t, c, srv.URL+"/v1/intake/samples", map[string]any{
		"samples": []map[string]any{
			{"id": "persist-1", "text": "重启后仍需存在的样本", "lang": "zh", "perms": []string{"read"}},
			{"id": "persist-2", "text": "重启后仍需存在的样本", "lang": "zh", "perms": []string{"read"}},
		},
	})

	// Simulate process restart: fresh store/service/mock over the same dir.
	st2, _ := store.New(dir)
	mock2, _ := rewrite.New(st2)
	svc2, _ := cluster.New(st2)
	srv2 := httptest.NewServer(api.New(svc2, mock2).Handler())
	defer srv2.Close()

	code, body := getJSON(t, clientFor(t, srv2), srv2.URL+"/v1/mapping")
	if code != 200 {
		t.Fatalf("mapping after restart status=%d", code)
	}
	mappings := body["mappings"].([]any)
	if len(mappings) != 2 {
		t.Fatalf("mapping after restart = %d entries want 2", len(mappings))
	}
	code, stats := getJSON(t, clientFor(t, srv2), srv2.URL+"/v1/stats")
	if code != 200 || stats["clustersTotal"].(float64) != 1 || stats["excludedTotal"].(float64) != 1 {
		t.Fatalf("stats after restart wrong: %d %v", code, stats)
	}
}
