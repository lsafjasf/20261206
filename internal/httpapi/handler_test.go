package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tooltrace/internal/cache"
	"tooltrace/internal/provenance"
	"tooltrace/internal/service"
	"tooltrace/internal/tool"
)

func newHandler(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	origin := tool.NewMock("search", "3.2.0", "source-primary")
	primary := tool.NewProxy("edge-proxy", "1.4.1", "source-proxy", origin)
	fallback := tool.NewDegraded("search-legacy", "2.9.7", "source-fallback")
	store := provenance.NewStore(filepath.Join(dir, "lineage.json"))
	diskCache, err := cache.New(filepath.Join(dir, "cache"), 8, nil)
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	svc := service.New(primary, fallback, diskCache, store)
	return New(svc).Routes()
}

func doQuery(t *testing.T, handler http.Handler, url string) map[string]any {
	t.Helper()
	body := bytes.NewBufferString(`{"toolName":"search","params":{"q":"widget"}}`)
	req := httptest.NewRequest(http.MethodPost, url, body)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return payload
}

func TestQueryCompactThenExpanded(t *testing.T) {
	handler := newHandler(t)

	compact := doQuery(t, handler, "/query")
	if _, exists := compact["evidence"]; exists {
		t.Fatal("compact response must not embed evidence")
	}
	if compact["evidenceExpandable"] != true {
		t.Fatal("compact response must advertise expandable evidence")
	}

	expanded := doQuery(t, handler, "/query?expand=1")
	evidence, ok := expanded["evidence"].(map[string]any)
	if !ok {
		t.Fatalf("expanded response missing evidence: %+v", expanded)
	}
	if evidence["toolVersion"] != "3.2.0" {
		t.Fatalf("evidence missing tool version: %+v", evidence)
	}
	if evidence["cachePath"] == "" {
		t.Fatal("evidence missing cache path")
	}
	chain, ok := evidence["chain"].([]any)
	if !ok || len(chain) != 2 {
		t.Fatalf("evidence chain should hold origin + proxy: %+v", evidence["chain"])
	}
	if expanded["cacheHit"] != true {
		t.Fatal("second identical request should be reported as a cache hit")
	}
}
