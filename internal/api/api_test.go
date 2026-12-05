package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"idemprecon/internal/api"
	"idemprecon/internal/downstream"
	"idemprecon/internal/model"
	"idemprecon/internal/service"
	"idemprecon/internal/store"
)

type apiClient struct {
	t *testing.T
	h http.Handler
}

func newHarness(t *testing.T) (*apiClient, *downstream.Client) {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ds := downstream.New()
	svc := service.New(st, ds)
	srv := api.NewServer(svc, ds)
	return &apiClient{t: t, h: srv.Handler()}, ds
}

func (c *apiClient) post(path string, body any) (int, map[string]any) {
	c.t.Helper()
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (c *apiClient) get(path string) (int, map[string]any) {
	c.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func leaseToken(t *testing.T, resp map[string]any) int64 {
	t.Helper()
	lease, ok := resp["lease"].(map[string]any)
	if !ok {
		t.Fatalf("no lease in response: %v", resp)
	}
	return int64(lease["fencingToken"].(float64))
}

func TestEndToEndTimeoutReconcileAndStatusPage(t *testing.T) {
	c, ds := newHarness(t)
	ds.SetBehavior("order-1", downstream.BehaviorTimeout)

	if code, _ := c.post("/v1/mock/behavior", map[string]any{"key": "order-1", "behavior": "timeout"}); code != http.StatusOK {
		t.Fatalf("set behavior status=%d", code)
	}

	code, leaseResp := c.post("/v1/leases", map[string]any{"key": "order-1", "agentId": "agent-1", "requestId": "r1"})
	if code != http.StatusOK {
		t.Fatalf("acquire: %d %v", code, leaseResp)
	}
	token := leaseToken(t, leaseResp)

	code, subResp := c.post("/v1/effects", map[string]any{
		"key": "order-1", "action": "charge", "params": map[string]any{"amount": 42},
		"fencingToken": token, "agentId": "agent-1",
	})
	if code != http.StatusOK {
		t.Fatalf("submit: %d %v", code, subResp)
	}

	code, recResp := c.post("/v1/reconcile", map[string]any{
		"key": "order-1", "fencingToken": token, "agentId": "agent-1",
	})
	if code != http.StatusOK {
		t.Fatalf("reconcile: %d %v", code, recResp)
	}
	record := recResp["record"].(map[string]any)
	if record["status"] != string(model.StatusSuccess) {
		t.Fatalf("expected reconciled success, got %v", record["status"])
	}

	code, status := c.get("/v1/status.json")
	if code != http.StatusOK {
		t.Fatalf("status json: %d", code)
	}
	counts := status["counts"].(map[string]any)
	if counts[string(model.StatusSuccess)].(float64) != 1 {
		t.Fatalf("status board counts: %v", counts)
	}

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("幂等键对账状态页")) {
		t.Fatalf("status page failed: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestFrozenKeyReturns423AndStaleTokenReturns409(t *testing.T) {
	c, ds := newHarness(t)
	ds.SetBehavior("order-2", downstream.BehaviorAmbiguous)

	_, leaseResp := c.post("/v1/leases", map[string]any{"key": "order-2", "agentId": "agent-1"})
	token := leaseToken(t, leaseResp)

	c.post("/v1/effects", map[string]any{
		"key": "order-2", "action": "charge", "fencingToken": token, "agentId": "agent-1",
	})
	code, _ := c.post("/v1/reconcile", map[string]any{
		"key": "order-2", "fencingToken": token, "agentId": "agent-1",
	})
	if code != http.StatusLocked {
		t.Fatalf("reconcile ambiguous should be 423, got %d", code)
	}
	code, _ = c.post("/v1/leases", map[string]any{"key": "order-2", "agentId": "agent-2"})
	if code != http.StatusLocked {
		t.Fatalf("acquire on frozen key should be 423, got %d", code)
	}

	// A different key demonstrates stale fencing -> 409.
	_, other := c.post("/v1/leases", map[string]any{"key": "order-3", "agentId": "agent-1"})
	oldToken := leaseToken(t, other)
	_, newer := c.post("/v1/leases", map[string]any{"key": "order-3", "agentId": "agent-2"})
	newToken := leaseToken(t, newer)
	if newToken == oldToken {
		t.Fatal("fencing token must rotate")
	}
	code, _ = c.post("/v1/effects", map[string]any{
		"key": "order-3", "action": "charge", "fencingToken": oldToken, "agentId": "agent-1",
	})
	if code != http.StatusConflict {
		t.Fatalf("stale token should be 409, got %d", code)
	}
}

func TestParamMismatchAndBadRequest(t *testing.T) {
	c, _ := newHarness(t)
	_, leaseResp := c.post("/v1/leases", map[string]any{"key": "order-4", "agentId": "agent-1"})
	token := leaseToken(t, leaseResp)

	c.post("/v1/effects", map[string]any{
		"key": "order-4", "action": "charge", "params": map[string]any{"amount": 1},
		"fencingToken": token, "agentId": "agent-1",
	})
	code, _ := c.post("/v1/effects", map[string]any{
		"key": "order-4", "action": "charge", "params": map[string]any{"amount": 2},
		"fencingToken": token, "agentId": "agent-1",
	})
	if code != http.StatusConflict {
		t.Fatalf("param mismatch should be 409, got %d", code)
	}

	if code, _ := c.post("/v1/leases", map[string]any{"agentId": "agent-1"}); code != http.StatusBadRequest {
		t.Fatalf("missing key should be 400, got %d", code)
	}
	if code, _ := c.get("/v1/records/does-not-exist"); code != http.StatusNotFound {
		t.Fatalf("missing record should be 404, got %d", code)
	}
}
