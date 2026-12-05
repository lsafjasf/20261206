package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"abquality/internal/experiment"
	"abquality/internal/httpapi"
	"abquality/internal/mock"
	"abquality/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	repo, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine := experiment.NewEngine(repo, mock.NewSource("http-seed", 0.05))
	return httpapi.New(engine).Handler()
}

func do(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("invalid JSON response: %v", err)
		}
	}
	return rec.Code, out
}

func TestHTTPEndToEnd(t *testing.T) {
	h := newTestServer(t)

	if code, body := do(t, h, http.MethodGet, "/health", nil); code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("health failed: %d %v", code, body)
	}

	spec := map[string]any{
		"id": "http-exp", "modelVersion": "m1", "configVersion": "c1",
		"sampleVersion": "s1", "scenarios": []string{"search"},
		"anomalyRateLimit": 0.9,
		"metrics": []map[string]any{
			{"name": "latency", "type": "latency", "primary": true,
				"alpha": 0.05, "beta": 0.2, "mde": 10, "sigmaSd": 25},
		},
	}
	code, body := do(t, h, http.MethodPost, "/v1/experiments", spec)
	if code != http.StatusCreated {
		t.Fatalf("create failed: %d %v", code, body)
	}

	code, body = do(t, h, http.MethodPost, "/v1/experiments/http-exp/ingest", map[string]string{
		"subjectId": "user-1", "caller": "gateway", "scenario": "search",
	})
	if code != http.StatusOK {
		t.Fatalf("ingest failed: %d %v", code, body)
	}

	code, body = do(t, h, http.MethodPost, "/v1/experiments/http-exp/ingest", map[string]string{
		"subjectId": "", "caller": "gateway", "scenario": "search",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ingest, got %d", code)
	}

	code, body = do(t, h, http.MethodPost, "/v1/experiments/http-exp/evaluate", nil)
	if code != http.StatusOK {
		t.Fatalf("evaluate failed: %d %v", code, body)
	}
	if body["note"] == nil {
		t.Fatalf("expected insufficient-sample note, got %v", body)
	}

	code, body = do(t, h, http.MethodPost, "/v1/experiments/http-exp/rollback", map[string]string{
		"detail": "http rollback",
	})
	if code != http.StatusOK {
		t.Fatalf("rollback failed: %d %v", code, body)
	}

	code, body = do(t, h, http.MethodGet, "/v1/experiments/http-exp/receipts", nil)
	if code != http.StatusOK {
		t.Fatalf("receipts failed: %d %v", code, body)
	}
	code, _ = do(t, h, http.MethodGet, "/v1/experiments/unknown", nil)
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown experiment, got %d", code)
	}
}
