package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pendingq/internal/service"
	"pendingq/internal/store"
)

func newTestServer(t *testing.T) (http.Handler, *service.Service) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc, err := service.New(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	return New(svc).Handler(), svc
}

func post(t *testing.T, h http.Handler, path string, body any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func get(t *testing.T, h http.Handler, path string) (int, any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestHTTPEndToEndAndStaleVersionConflict(t *testing.T) {
	h, _ := newTestServer(t)

	code, _ := post(t, h, "/tasks", map[string]any{"id": "t1", "title": "任务一", "timeout_seconds": 3600})
	if code != http.StatusCreated {
		t.Fatalf("create task status = %d", code)
	}
	code, _ = post(t, h, "/tasks/t1/plans", map[string]any{
		"plan_id": "p1",
		"title":   "计划一",
		"questions": []map[string]any{
			{"key": "q1", "text": "问题一"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("add plan status = %d", code)
	}

	// 旧版本提交受理应得到 409。
	code, body := post(t, h, "/tasks/t1/plans", map[string]any{
		"plan_id": "p2",
		"title":   "计划二",
		"questions": []map[string]any{
			{"key": "q2", "text": "问题二"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("add second plan status = %d", code)
	}
	code, body = post(t, h, "/tasks/t1/intake", map[string]any{
		"version": 1,
		"segments": []map[string]any{
			{"segment_id": "s1", "question_key": "q1", "caller": "user", "action": "answer", "value": "yes"},
		},
	})
	if code != http.StatusConflict || body["error"] == "" {
		t.Fatalf("expected 409 conflict, got %d %v", code, body)
	}

	code, body = post(t, h, "/tasks/t1/intake", map[string]any{
		"version": 2,
		"segments": []map[string]any{
			{"segment_id": "s1", "question_key": "q1", "caller": "user", "action": "answer", "value": "yes"},
			{"segment_id": "bad", "question_key": "nope", "caller": "user", "action": "answer", "value": "x"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("intake status = %d body=%v", code, body)
	}

	code, queueRaw := get(t, h, "/tasks/t1/queue")
	if code != http.StatusOK {
		t.Fatalf("queue status = %d", code)
	}
	queue := queueRaw.([]any)
	if len(queue) != 1 {
		t.Fatalf("only q2 should remain pending, got %v", queue)
	}

	code, _ = get(t, h, "/tasks/missing")
	if code != http.StatusNotFound {
		t.Fatalf("missing task status = %d", code)
	}
	code, _ = get(t, h, "/healthz")
	if code != http.StatusOK {
		t.Fatalf("healthz status = %d", code)
	}
}
