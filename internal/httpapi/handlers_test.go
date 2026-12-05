package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"factcheck/internal/engine"
	"factcheck/internal/store"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	outDir := t.TempDir()
	st, err := store.New(filepath.Join("..", "..", "data"), outDir)
	if err != nil {
		t.Fatalf("store init: %v", err)
	}
	return New(st, engine.New(st.Dataset())), outDir
}

func do(t *testing.T, h http.Handler, method, target string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var decoded map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("decode response %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, decoded
}

func TestCheckEndpointSplitsSupportAndRefute(t *testing.T) {
	srv, _ := newTestServer(t)
	status, body := do(t, srv.Routes(), http.MethodGet,
		"/claims/CL-001/check?region=CN&asOf=2026-12-06T00:00:00Z", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d body=%v", status, body)
	}
	sentences, ok := body["sentences"].([]any)
	if !ok || len(sentences) != 2 {
		t.Fatalf("expected two sentence reports, got %v", body["sentences"])
	}
	first := sentences[0].(map[string]any)
	supporting := first["supporting"].([]any)
	refuting := first["refuting"].([]any)
	if len(supporting) == 0 || len(refuting) == 0 {
		t.Fatal("conflicting sources must appear side by side in separate arrays")
	}
	conflict := first["conflict"].(map[string]any)
	if conflict["hasConflict"] != true {
		t.Fatalf("expected flagged conflict: %v", conflict)
	}
	archived := first["archivedConclusions"].([]any)
	if len(archived) != 1 {
		t.Fatal("archived conclusion must remain visible in the recomputed chain")
	}
}

func TestAdjudicationWritesJSONAndArchivesPrevious(t *testing.T) {
	srv, outDir := newTestServer(t)
	payload := map[string]any{
		"claimId": "CL-001", "sentenceId": "S-001",
		"verdict": "refute", "reviewer": "reviewer-1",
		"rationale":   "新指南与共识声明反驳，撤稿预印本不计入；冲突来源并列保留。",
		"queryRegion": "CN", "retainedConflict": true,
	}
	status, body := do(t, srv.Routes(), http.MethodPost, "/adjudications", payload)
	if status != http.StatusCreated {
		t.Fatalf("status=%d body=%v", status, body)
	}
	if body["status"] != "active" {
		t.Fatalf("new adjudication should be active: %v", body)
	}
	second := payload
	second["reviewer"] = "reviewer-2"
	status, _ = do(t, srv.Routes(), http.MethodPost, "/adjudications", second)
	if status != http.StatusCreated {
		t.Fatalf("second adjudication status=%d", status)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "adjudications.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Adjudications []map[string]any `json:"adjudications"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.Adjudications) != 2 {
		t.Fatalf("both human verdicts must be retained, got %d", len(persisted.Adjudications))
	}
	if persisted.Adjudications[0]["status"] != "archived" {
		t.Fatalf("older verdict must be archived, not deleted: %v", persisted.Adjudications[0])
	}
}

func TestModelAnswerIsStoredAsCandidateOnly(t *testing.T) {
	srv, outDir := newTestServer(t)
	status, body := do(t, srv.Routes(), http.MethodPost,
		"/claims/CL-001/sentences/S-001/model-answer",
		map[string]any{"model": "demo-model", "region": "CN", "queryAsOf": "2026-12-06T00:00:00Z"})
	if status != http.StatusCreated {
		t.Fatalf("status=%d body=%v", status, body)
	}
	if body["requiresHumanReview"] != true {
		t.Fatal("model answers must require human review")
	}
	candidate := body["candidate"].(map[string]any)
	if candidate["status"] != "candidate" || candidate["kind"] != "model_candidate" {
		t.Fatalf("model output must stay a candidate: %v", candidate)
	}
	if candidate["suggestedVerdict"] != "conflicted" {
		t.Fatalf("conflicted evidence should produce a conflicted draft, got %v", candidate["suggestedVerdict"])
	}
	if _, err := os.Stat(filepath.Join(outDir, "adjudications.json")); !os.IsNotExist(err) {
		t.Fatal("model answer must not write the adjudication file")
	}
}

func TestUnknownClaimReturns404(t *testing.T) {
	srv, _ := newTestServer(t)
	status, body := do(t, srv.Routes(), http.MethodGet, "/claims/NOPE/check", nil)
	if status != http.StatusNotFound || body["error"] == "" {
		t.Fatalf("expected 404 with error message, got %d %v", status, body)
	}
}
