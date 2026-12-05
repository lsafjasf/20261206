package api

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"termsvc/internal/dictionary"
	"termsvc/internal/recall"
	"termsvc/internal/regional"
	"termsvc/internal/seed"
	"termsvc/internal/store"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	st := store.New(dir)
	prov, err := regional.LoadProvider(dir)
	if err != nil {
		// Seed first, then load the provider.
		engine0 := recall.NewEngine(nil)
		reg0 := recall.NewRegistry(st, engine0)
		dict0 := dictionary.NewService(st, reg0)
		if err := seed.Load(st, dict0); err != nil {
			t.Fatal(err)
		}
		prov, err = regional.LoadProvider(dir)
		if err != nil {
			t.Fatal(err)
		}
	}
	engine := recall.NewEngine(prov)
	reg := recall.NewRegistry(st, engine)
	dict := dictionary.NewService(st, reg)
	if err := seed.Load(st, dict); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, dict, reg, engine, prov, log.New(&bytes.Buffer{}, "", 0))
	return srv, httptest.NewServer(srv.Mux)
}

func do(t *testing.T, method, url string, body any) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	if resp.StatusCode >= 400 {
		t.Fatalf("%s %s -> %d: %v", method, url, resp.StatusCode, out)
	}
	return out
}

func TestHTTPEndToEnd(t *testing.T) {
	srv, ts := newTestServer(t)
	defer ts.Close()

	mapping := do(t, http.MethodGet, ts.URL+"/api/mappings/zh-en/finance", nil)
	if mapping["version"].(float64) != 0 {
		t.Fatalf("seed mapping missing: %v", mapping)
	}

	// Low-confidence seed term must be quarantined.
	quarantined, ok := mapping["quarantined"].([]any)
	if !ok || len(quarantined) != 1 {
		t.Fatalf("quarantined seed missing: %v", mapping)
	}
	lowTermID := quarantined[0].(map[string]any)["id"].(string)

	// Direct lock of low-confidence term is rejected.
	req, _ := http.NewRequest(http.MethodPost,
		ts.URL+"/api/mappings/zh-en/finance/approve",
		strings.NewReader(`{"termId":"`+lowTermID+`","action":"lock","actor":"rev"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d want 422", resp.StatusCode)
	}

	// Promote then lock.
	do(t, http.MethodPost, ts.URL+"/api/mappings/zh-en/finance/approve", map[string]any{
		"termId": lowTermID, "action": "promote", "actor": "rev", "newConfidence": 0.8,
	})
	locked := do(t, http.MethodPost, ts.URL+"/api/mappings/zh-en/finance/approve", map[string]any{
		"termId": lowTermID, "action": "lock", "actor": "rev",
		"preferredTranslation": "mortgage",
	})
	archive := locked["archive"].(map[string]any)
	if archive["affectedParagraphs"] == nil {
		t.Fatal("archive must include affected paragraphs")
	}

	// Register and run a query, then verify regional mock override.
	query := do(t, http.MethodPost, ts.URL+"/api/queries", map[string]any{
		"languagePair": "zh-en", "domain": "finance", "text": "按揭利率",
	})
	if query["id"] == nil {
		t.Fatal("query not registered")
	}
	recallResp := do(t, http.MethodPost, ts.URL+"/api/recall", map[string]any{
		"languagePair": "zh-en", "domain": "finance",
		"region": "hk", "text": "按揭利率",
	})
	result := recallResp["result"].(map[string]any)
	tags := result["tags"].([]any)
	if len(tags) != 1 {
		t.Fatalf("recall tags=%v", tags)
	}
	if tags[0].(map[string]any)["translation"] != "mortgage loan" {
		t.Fatalf("regional override not applied: %v", tags)
	}

	// Versions, audit trail and rollback endpoint are reachable.
	versions := do(t, http.MethodGet, ts.URL+"/api/mappings/zh-en/finance/versions", nil)
	if len(versions["versions"].([]any)) < 2 {
		t.Fatalf("versions=%v", versions)
	}
	var auditList []map[string]any
	getJSON(t, ts.URL+"/api/audits", &auditList)
	if len(auditList) == 0 {
		t.Fatal("audit trail empty")
	}

	rollback := do(t, http.MethodPost,
		ts.URL+"/api/mappings/zh-en/finance/rollback/1",
		map[string]any{"actor": "rev", "note": "rollback test"})
	if rollback["rollbackPoint"] == nil {
		t.Fatal("rollback archive must carry rollback point")
	}

	// Persisted JSON files exist on disk.
	if _, err := srv.Store.LoadMapping("zh-en", "finance"); err != nil {
		t.Fatal(err)
	}
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("GET %s -> %d", url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}
