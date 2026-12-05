package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/guard"
	"runtimeguard/internal/httpapi"
	"runtimeguard/internal/mock"
	"runtimeguard/internal/store"
)

func TestHTTPWriteGateApprovalAndBatches(t *testing.T) {
	dir := t.TempDir()
	provider, err := mock.New(dir)
	if err != nil {
		t.Fatalf("mock.New: %v", err)
	}
	storage, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	engine, err := guard.NewEngine(provider, storage)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	server := httptest.NewServer(httpapi.New(engine, provider, nil).Handler())
	defer server.Close()

	var plan domain.Plan
	doJSON(t, server.URL, http.MethodPost, "/api/plans", map[string]any{
		"caller": "alice", "name": "http plan",
		"steps": []map[string]any{
			{"id": "one", "action": "one", "required_capabilities": []string{"model/assistant"}},
			{"id": "two", "action": "two", "required_capabilities": []string{"model/assistant"}},
		},
	}, http.StatusCreated, &plan)

	doJSON(t, server.URL, http.MethodPost, "/api/plans/"+plan.ID+"/steps/one/execute",
		map[string]any{"caller": "alice"}, http.StatusOK, nil)

	var mutated struct {
		Scan guard.ScanReport `json:"scan"`
	}
	doJSON(t, server.URL, http.MethodPost, "/mock/capabilities/update", map[string]any{
		"caller": "ops",
		"capability": map[string]any{
			"id": "model/assistant", "kind": "model", "version": "gpt-5.2-mini",
		},
	}, http.StatusOK, &mutated)
	if mutated.Scan.BatchID == "" || !mutated.Scan.Gate.Paused {
		t.Fatalf("mutation scan = %+v", mutated.Scan)
	}

	var plans struct {
		Plans     []domain.Plan    `json:"plans"`
		Changes   []domain.Change  `json:"changes"`
		WriteGate domain.WriteGate `json:"write_gate"`
	}
	doJSON(t, server.URL, http.MethodGet, "/api/plans", nil, http.StatusOK, &plans)
	if !plans.WriteGate.Paused || len(plans.Changes) != 1 {
		t.Fatalf("plans response = %+v", plans)
	}
	if len(plans.Plans) != 1 || len(plans.Plans[0].ReconfirmationStepIDs()) != 2 {
		t.Fatalf("plans did not retain and flag stale steps: %+v", plans.Plans)
	}

	var blocked struct {
		Error struct {
			Code      string           `json:"code"`
			WriteGate domain.WriteGate `json:"write_gate"`
		} `json:"error"`
	}
	doJSON(t, server.URL, http.MethodPost, "/api/plans/"+plan.ID+"/steps/two/execute",
		map[string]any{"caller": "alice"}, http.StatusPreconditionRequired, &blocked)
	if blocked.Error.Code != "write_paused" || !blocked.Error.WriteGate.Paused {
		t.Fatalf("blocked response = %+v", blocked)
	}

	var batch domain.Batch
	doJSON(t, server.URL, http.MethodGet, "/api/batches/"+mutated.Scan.BatchID, nil, http.StatusOK, &batch)
	if len(batch.Changes) != 1 || len(batch.OldResults) != 1 || batch.OldResults[0].StepID != "one" {
		t.Fatalf("batch = %+v", batch)
	}

	var approval struct {
		Batch domain.Batch     `json:"batch"`
		Gate  domain.WriteGate `json:"write_gate"`
	}
	doJSON(t, server.URL, http.MethodPost, "/api/changes/"+plans.Changes[0].ID+"/approve",
		map[string]any{"caller": "reviewer", "note": "accepted"}, http.StatusOK, &approval)
	if approval.Gate.Paused || len(approval.Batch.Approvals) != 1 {
		t.Fatalf("approval = %+v", approval)
	}

	var result domain.StepResult
	doJSON(t, server.URL, http.MethodPost, "/api/plans/"+plan.ID+"/steps/two/execute",
		map[string]any{"caller": "alice"}, http.StatusOK, &result)
	if result.CapabilityDigests["model/assistant"] == "" {
		t.Fatalf("result = %+v", result)
	}

	var failures struct {
		Failures []domain.Failure `json:"failures"`
	}
	doJSON(t, server.URL, http.MethodGet, "/api/failures?caller=alice", nil, http.StatusOK, &failures)
	if len(failures.Failures) == 0 {
		t.Fatal("blocked HTTP write was not retained")
	}
}

func TestHTTPMockFailuresAndDelayedCalls(t *testing.T) {
	dir := t.TempDir()
	provider, err := mock.New(dir)
	if err != nil {
		t.Fatalf("mock.New: %v", err)
	}
	storage, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	engine, err := guard.NewEngine(provider, storage)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	server := httptest.NewServer(httpapi.New(engine, provider, nil).Handler())
	defer server.Close()

	doJSON(t, server.URL, http.MethodPost, "/mock/capabilities/remove",
		map[string]any{"caller": "worker", "id": "tool/missing"}, http.StatusNotFound, nil)

	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	doJSON(t, server.URL, http.MethodPost, "/mock/capabilities/delay",
		map[string]any{"caller": "ops", "id": "tool/search", "until": until}, http.StatusOK, nil)
	doJSON(t, server.URL, http.MethodPost, "/mock/invoke",
		map[string]any{"caller": "worker", "capability_id": "tool/search", "operation": "tool.call"},
		http.StatusAccepted, nil)

	var calls struct {
		Calls []mock.CallRecord `json:"calls"`
	}
	doJSON(t, server.URL, http.MethodGet, "/mock/calls?caller=worker", nil, http.StatusOK, &calls)
	if len(calls.Calls) != 2 {
		t.Fatalf("worker calls = %+v", calls.Calls)
	}
	if calls.Calls[0].Status != mock.CallFailed || calls.Calls[1].Status != mock.CallPending {
		t.Fatalf("call statuses = %+v", calls.Calls)
	}
}

func doJSON(t *testing.T, base, method, path string, body any, want int, dst any) {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw := new(bytes.Buffer)
	_, _ = raw.ReadFrom(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s status = %d, want %d; body=%s", method, path, resp.StatusCode, want, raw.String())
	}
	if dst != nil {
		if err := json.Unmarshal(raw.Bytes(), dst); err != nil {
			t.Fatalf("%s %s decode: %v; body=%s", method, path, err, fmt.Sprint(raw.String()))
		}
	}
}
