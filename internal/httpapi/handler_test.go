package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"arbiter/internal/service"
	"arbiter/internal/store"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return New(service.New(st))
}

func doJSON(t *testing.T, h http.Handler, method, path string, body interface{}) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var decoded map[string]interface{}
	if rec.Code >= 200 && rec.Code < 300 && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
			var asArray []interface{}
			if err2 := json.Unmarshal(rec.Body.Bytes(), &asArray); err2 != nil {
				t.Fatalf("decode response: %v", err)
			}
		}
	}
	return rec, decoded
}

func TestHTTPMockConflictFlow(t *testing.T) {
	h := newTestHandler(t)

	rec, body := doJSON(t, h, http.MethodPost, "/api/mock/contradictions", map[string]string{
		"claimId": "c1", "citationId": "cit1", "annotationVersion": "v7",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("ingest status = %d body=%s", rec.Code, rec.Body.String())
	}
	item := body["item"].(map[string]interface{})
	if item["state"] != "conflicted" {
		t.Fatalf("expected conflicted, got %v", item["state"])
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/items/c1/cit1/v7", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get item status = %d", rec.Code)
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/decisions", map[string]interface{}{
		"key": map[string]string{
			"claimId": "c1", "citationId": "cit1", "annotationVersion": "v7",
		},
		"arbiterId": "arb", "outcome": "supports", "reason": "final",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("decide status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/outbox", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("outbox status = %d", rec.Code)
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/items/missing/missing/v0", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHTTPSessionStepByStep(t *testing.T) {
	h := newTestHandler(t)

	rec, body := doJSON(t, h, http.MethodPost, "/api/sessions", map[string]string{"annotatorId": "ann"})
	if rec.Code != http.StatusOK {
		t.Fatalf("create session = %d", rec.Code)
	}
	sessionID := body["id"].(string)

	rec, _ = doJSON(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/steps", map[string]interface{}{
		"note": "step 1",
		"items": []map[string]interface{}{{
			"key": map[string]string{
				"claimId": "c2", "citationId": "cit2", "annotationVersion": "v1",
			},
			"citation": map[string]string{"id": "cit2", "source": "src"},
			"verdict":  "supports",
			"reason":   "ok",
		}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add step = %d body=%s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/comparison", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("comparison = %d body=%s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/finalize", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("finalize = %d", rec.Code)
	}
}
