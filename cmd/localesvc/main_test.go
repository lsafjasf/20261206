package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"localesvc/internal/locale"
	"localesvc/internal/replay"
	"localesvc/internal/service"
	"localesvc/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	catalog, err := locale.LoadCatalog("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "entries.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(locale.NewEngine(catalog), st)
	suite, err := replay.LoadSuite("../../testdata/replay/samples.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/check", handleCheck(svc))
	mux.HandleFunc("POST /v1/entries/{id}/revise", handleRevise(svc))
	mux.HandleFunc("POST /v1/recompute", handleRecompute(svc))
	mux.HandleFunc("GET /v1/entries/{id}/history", handleHistory(svc))
	mux.HandleFunc("POST /v1/replay", handleReplay(replay.NewRunner(locale.NewEngine(catalog)), suite))
	return mux
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPEndToEnd(t *testing.T) {
	h := newTestServer(t)

	rec := do(t, h, "POST", "/v1/check", map[string]any{
		"fields": []map[string]any{
			{"id": "amount", "locale": "de-DE", "kind": "currency", "raw": "1234.5"},
			{"id": "when", "locale": "zh-CN", "kind": "datetime", "raw": "2026-01-15T16:30:00Z"},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, "POST", "/v1/entries/amount/revise", map[string]any{
		"localized": "1.234,50 € geprüft", "reason": "human fix",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("revise status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, "POST", "/v1/recompute", map[string]any{
		"locales": []string{"de-DE"}, "kinds": []string{"currency"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recompute status=%d body=%s", rec.Code, rec.Body.String())
	}
	var report map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &report)
	skipped, _ := report["skippedManual"].([]any)
	if len(skipped) != 1 || skipped[0] != "amount" {
		t.Fatalf("manual entry not protected via HTTP: %s", rec.Body.String())
	}

	rec = do(t, h, "GET", "/v1/entries/amount/history", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("history status=%d", rec.Code)
	}
	var history map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &history)
	if len(history["versions"].([]any)) != 2 {
		t.Fatalf("expected 2 versions, got %s", rec.Body.String())
	}

	rec = do(t, h, "POST", "/v1/replay", map[string]any{
		"callerId": "billing-ui", "runNumber": "RUN-20261206-001",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replay should pass, status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, "POST", "/v1/replay", map[string]any{
		"callerId": "intruder", "runNumber": "RUN-20261206-001",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("replay should reject wrong caller, status=%d", rec.Code)
	}
}
