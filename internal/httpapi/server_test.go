package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"slideqa/internal/deck"
	"slideqa/internal/index"
	"slideqa/internal/qa"
	"slideqa/internal/relocate"
	"slideqa/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	registry, err := deck.LoadDir(filepath.Join("..", "..", "mockdata"))
	if err != nil {
		t.Fatalf("load decks: %v", err)
	}
	evidenceIndex := index.Build(registry)
	snapshotStore, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("snapshot store: %v", err)
	}
	server := NewServer(
		registry,
		evidenceIndex,
		qa.NewEngine(evidenceIndex, registry),
		relocate.New(registry),
		snapshotStore,
	)
	mux := http.NewServeMux()
	server.Register(mux)
	return httptest.NewServer(mux), ""
}

func postJSON(t *testing.T, url string, payload any) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.StatusCode, decoded
}

func TestAskThenFetchSnapshot(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	status, body := postJSON(t, server.URL+"/v1/ask", map[string]any{
		"deckId":   "q3-review",
		"version":  "v1",
		"question": "Q3 营收是多少？请结合讲稿和图表说明",
	})
	if status != http.StatusOK {
		t.Fatalf("ask status = %d body = %v", status, body)
	}
	if body["status"] != "answered" {
		t.Fatalf("answer status = %v", body["status"])
	}
	snapshotID, _ := body["snapshotId"].(string)
	if snapshotID == "" {
		t.Fatal("snapshotId missing")
	}

	listResp, err := http.Get(server.URL + "/v1/snapshots")
	if err != nil {
		t.Fatalf("list snapshots: %v", err)
	}
	defer listResp.Body.Close()
	var list map[string]any
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	items, _ := list["snapshots"].([]any)
	if len(items) != 1 {
		t.Fatalf("want 1 snapshot, got %v", items)
	}

	getResp, err := http.Get(server.URL + "/v1/snapshots/" + snapshotID)
	if err != nil {
		t.Fatalf("get snapshot: %v", err)
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("snapshot fetch status = %d", getResp.StatusCode)
	}
	var snapshot map[string]any
	if err := json.NewDecoder(getResp.Body).Decode(&snapshot); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	payload, _ := snapshot["payload"].(map[string]any)
	receipts, _ := payload["receipts"].([]any)
	if len(receipts) == 0 {
		t.Fatal("persisted snapshot must contain receipts")
	}
	if _, ok := payload["sourceMapping"].([]any); !ok {
		t.Fatal("persisted snapshot must contain sourceMapping")
	}
	if snapshot["savedAt"] == nil {
		t.Fatal("persisted snapshot must record savedAt")
	}
}

func TestConflictAndMissingNotesOverHTTP(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	_, conflict := postJSON(t, server.URL+"/v1/ask", map[string]any{
		"deckId":   "q3-review",
		"version":  "v1",
		"question": "NPS 到底是多少？",
	})
	if conflict["status"] != "conflict" {
		t.Fatalf("want conflict, got %v", conflict["status"])
	}

	_, missing := postJSON(t, server.URL+"/v1/ask", map[string]any{
		"deckId":   "q3-review",
		"version":  "v1",
		"question": "合规审计的讲稿里说了什么？",
	})
	if missing["status"] != "insufficient_evidence" {
		t.Fatalf("want insufficient_evidence, got %v", missing["status"])
	}
	warnings, _ := json.Marshal(missing["warnings"])
	if !strings.Contains(string(warnings), "missing") {
		t.Fatalf("missing-notes warning absent: %v", missing["warnings"])
	}
}

func TestRelocateEndpoint(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	status, body := postJSON(t, server.URL+"/v1/relocate", map[string]any{
		"deckId":      "q3-review",
		"fromVersion": "v1",
		"toVersion":   "v2",
		"oldPageId":   "p1-overview",
		"oldPageNum":  1,
		"oldSources": []map[string]any{
			{
				"channel": "figure",
				"deckId":  "q3-review",
				"version": "v1",
				"pageId":  "p1-overview",
				"pageNum": 1,
				"shapeId": "fig-1",
				"region":  map[string]any{"x": 72, "y": 120, "width": 320, "height": 200},
				"excerpt": "柱状图显示 Q3 营收 1200 万元，高于 Q2 的 1050 万元。",
			},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("relocate status = %d body = %v", status, body)
	}
	if body["status"] != "relocated_region_drifted" {
		t.Fatalf("relocate status = %v", body["status"])
	}
	if int(body["newPageNum"].(float64)) != 2 || body["pageMoved"] != true {
		t.Fatalf("page relocation wrong: %v", body)
	}
}

func TestHealthAndDecks(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	resp, err := http.Get(server.URL + "/healthz")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}

	deckResp, err := http.Get(server.URL + "/v1/decks")
	if err != nil {
		t.Fatalf("decks: %v", err)
	}
	defer deckResp.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(deckResp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode decks: %v", err)
	}
	decks, _ := decoded["decks"].([]any)
	if len(decks) != 1 {
		t.Fatalf("want 1 deck, got %v", decks)
	}
}
