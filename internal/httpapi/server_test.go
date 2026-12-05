package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"datacard/internal/datacard"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	seed, err := datacard.LoadSeed(filepath.Join("..", "..", "data"))
	if err != nil {
		t.Fatalf("load seed: %v", err)
	}
	service, err := datacard.NewService(seed, filepath.Join(t.TempDir(), "archive.json"), nil)
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	server := New(service)
	testServer := httptest.NewServer(server.Handler())
	t.Cleanup(testServer.Close)
	return testServer
}

func doJSON(t *testing.T, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return response.StatusCode, payload
}

func TestHTTPHealthCardDiffAndMockDistribution(t *testing.T) {
	server := newTestServer(t)

	status, payload := doJSON(t, http.MethodGet, server.URL+"/healthz", nil)
	if status != http.StatusOK || !strings.Contains(string(payload), `"service":"datacard"`) {
		t.Fatalf("health response status=%d body=%s", status, payload)
	}

	status, payload = doJSON(t, http.MethodGet, server.URL+"/api/v1/cards/orders/versions/v1", nil)
	if status != http.StatusOK {
		t.Fatalf("get card status=%d body=%s", status, payload)
	}
	var card datacard.DataCard
	if err := json.Unmarshal(payload, &card); err != nil {
		t.Fatalf("decode card: %v", err)
	}
	if len(card.Fields) != 6 || card.QualitySummary.AnomalyTotal != 91 {
		t.Fatalf("unexpected card: fields=%d anomalies=%d", len(card.Fields), card.QualitySummary.AnomalyTotal)
	}

	status, payload = doJSON(t, http.MethodGet,
		server.URL+"/api/v1/schema-diff/orders?from=v1&to=v2", nil)
	if status != http.StatusOK {
		t.Fatalf("diff status=%d body=%s", status, payload)
	}
	var diff datacard.SchemaDiff
	if err := json.Unmarshal(payload, &diff); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	if len(diff.RemovedFields) != 1 || diff.RemovedFields[0] != "legacy_channel" || len(diff.UnitChanges) != 2 {
		t.Fatalf("diff unexpected: %+v", diff)
	}

	status, payload = doJSON(t, http.MethodGet,
		server.URL+"/api/v1/mock-distribution/orders?version=v1", nil)
	if status != http.StatusOK || !strings.Contains(string(payload), `"DEPRECATED_VALUE"`) {
		t.Fatalf("mock distribution status=%d body=%s", status, payload)
	}

	status, _ = doJSON(t, http.MethodGet, server.URL+"/api/v1/cards/orders/versions/missing", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing card status=%d, want 404", status)
	}
}

func TestHTTPSegmentPatchAndRollbackPreserveNote(t *testing.T) {
	server := newTestServer(t)
	note := "HTTP 人工说明：回滚后也必须保留。"
	patchURL := server.URL + "/api/v1/cards/orders/versions/v1/fields/order_amount/segments/manual_note"
	status, payload := doJSON(t, http.MethodPatch, patchURL, map[string]string{
		"actor":  "http-steward",
		"value":  note,
		"reason": "接口逐段修订",
	})
	if status != http.StatusOK {
		t.Fatalf("patch segment status=%d body=%s", status, payload)
	}
	var patchResponse struct {
		Card     datacard.DataCard        `json:"card"`
		Revision datacard.SegmentRevision `json:"revision"`
	}
	if err := json.Unmarshal(payload, &patchResponse); err != nil {
		t.Fatalf("decode patch response: %v", err)
	}
	var amount *datacard.FieldCard
	for i := range patchResponse.Card.Fields {
		if patchResponse.Card.Fields[i].Name == "order_amount" {
			amount = &patchResponse.Card.Fields[i]
		}
	}
	if amount == nil || amount.ManualNote == nil || amount.ManualNote.Value != note {
		t.Fatalf("patched manual note missing: %+v", amount)
	}
	if patchResponse.Revision.Actor != "http-steward" || patchResponse.Revision.Segment != "manual_note" {
		t.Fatalf("revision unexpected: %+v", patchResponse.Revision)
	}

	status, payload = doJSON(t, http.MethodPatch,
		server.URL+"/api/v1/cards/orders/versions/v1/fields/order_amount/segments/sensitivity",
		map[string]string{"actor": "security", "value": "invalid-level"})
	if status != http.StatusBadRequest || !strings.Contains(string(payload), "INVALID_SENSITIVITY") {
		t.Fatalf("invalid sensitivity status=%d body=%s", status, payload)
	}

	status, payload = doJSON(t, http.MethodPost,
		server.URL+"/api/v1/schemas/orders/activate",
		map[string]string{"version": "v2", "actor": "http-governance", "reason": "HTTP activate"})
	if status != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", status, payload)
	}

	status, payload = doJSON(t, http.MethodPost,
		server.URL+"/api/v1/schemas/orders/rollback",
		map[string]string{"version": "v1", "actor": "http-governance", "reason": "HTTP rollback"})
	if status != http.StatusOK {
		t.Fatalf("rollback status=%d body=%s", status, payload)
	}
	var rollbackResponse struct {
		Card  datacard.DataCard     `json:"card"`
		Event datacard.ControlEvent `json:"event"`
	}
	if err := json.Unmarshal(payload, &rollbackResponse); err != nil {
		t.Fatalf("decode rollback response: %v", err)
	}
	restoredLegacy := false
	if rollbackResponse.Event.Type != "schema_rollback" || rollbackResponse.Card.RecomputeReason != "schema_rollback:v2->v1" {
		t.Fatalf("rollback response incorrect: event=%+v reason=%q",
			rollbackResponse.Event, rollbackResponse.Card.RecomputeReason)
	}
	for _, field := range rollbackResponse.Card.Fields {
		if field.Name == "order_amount" && (field.ManualNote == nil || field.ManualNote.Value != note) {
			t.Fatalf("rollback overwrote HTTP manual note: %+v", field.ManualNote)
		}
		if field.Name == "legacy_channel" {
			restoredLegacy = true
		}
	}
	if !restoredLegacy {
		t.Fatal("v1 rollback card did not restore legacy_channel")
	}
}
