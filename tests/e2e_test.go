package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"reconcile/internal/api"
	"reconcile/internal/domain"
	"reconcile/internal/external"
	"reconcile/internal/recjournal"
	"reconcile/internal/reconcile"
	"reconcile/internal/store"
)

func newServer(t *testing.T, cfg external.Config) (string, *reconcile.Service) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	st := store.New(dir)
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	var counter uint64
	idGen := func(prefix string) string {
		return fmt.Sprintf("%s-%d", prefix, atomic.AddUint64(&counter, 1))
	}
	conflictJournal := recjournal.New[domain.ConflictRecord](filepath.Join(dir, "journal"))
	compJournal := recjournal.New[domain.CompensationRecord](filepath.Join(dir, "journal"))
	svc := reconcile.NewService(st, nil, conflictJournal, compJournal, idGen)

	ts := httptest.NewServer(api.NewHandler(svc).Router())
	t.Cleanup(ts.Close)

	mock := external.NewMockService(cfg, external.HTTPCallbackHandler(ts.URL+"/internal/callback"))
	svc.SetExternal(mock)
	return ts.URL, svc
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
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

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.StatusCode, decoded
}

func TestHTTPEndToEndDuplicateBlockAndDelayedCallback(t *testing.T) {
	baseURL, _ := newServer(t, external.Config{
		CallbackDelay:  30 * time.Millisecond,
		DuplicateDelay: 15 * time.Millisecond,
		DuplicateCount: 1,
	})

	body := map[string]string{"request_id": "req-e2e-1", "idempotency_key": "idem-e2e-1"}
	status, first := postJSON(t, baseURL+"/api/v1/tasks", body)
	if status != http.StatusOK {
		t.Fatalf("first submit status=%d body=%v", status, first)
	}
	taskID, _ := first["task_id"].(string)

	// 对账前重复提交必须被拒绝。
	status, dup := postJSON(t, baseURL+"/api/v1/tasks", body)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 duplicate block, got %d (%v)", status, dup)
	}

	// 等待延迟回包 + 重复回包，服务应自动对账到 RECONCILED。
	deadline := time.Now().Add(2 * time.Second)
	var final map[string]any
	for time.Now().Before(deadline) {
		status, got := getJSON(t, baseURL+"/api/v1/tasks/"+taskID)
		if status != http.StatusOK {
			t.Fatalf("get task: %d", status)
		}
		if got["local_status"] == string(domain.StatusReconciled) {
			final = got
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if final == nil {
		t.Fatal("task did not reconcile after delayed callbacks")
	}
	if final["external_status"] != string(domain.ExtSuccess) {
		t.Fatalf("external status not shown alongside local: %v", final)
	}

	// 已对账后幂等回放返回 replay=true，且不是 409。
	status, replay := postJSON(t, baseURL+"/api/v1/tasks", body)
	if status != http.StatusOK || replay["replay"] != true {
		t.Fatalf("expected reconciled replay, got %d %v", status, replay)
	}
}

func TestV2IncludesSnapshotHistoryWhileV1OmitsIt(t *testing.T) {
	baseURL, _ := newServer(t, external.Config{
		CallbackDelay:  20 * time.Millisecond,
		DuplicateCount: 0,
	})

	body := map[string]string{"request_id": "req-e2e-2", "idempotency_key": "idem-e2e-2"}
	_, created := postJSON(t, baseURL+"/api/v2/tasks", body)
	taskID, _ := created["task_id"].(string)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, got := getJSON(t, baseURL+"/api/v2/tasks/"+taskID)
		if got["local_status"] == string(domain.StatusReconciled) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	_, v1 := getJSON(t, baseURL+"/api/v1/tasks/"+taskID)
	if _, exists := v1["snapshots"]; exists {
		t.Fatalf("v1 must not expose snapshots: %v", v1)
	}
	_, v2 := getJSON(t, baseURL+"/api/v2/tasks/"+taskID)
	snapshots, ok := v2["snapshots"].([]any)
	if !ok || len(snapshots) < 2 {
		t.Fatalf("v2 must include snapshot history, got %v", v2)
	}
}
