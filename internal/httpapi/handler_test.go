package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"incidentkb/internal/incident"
	"incidentkb/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	root := filepath.Join("..", "..", "data", "mock_cases.json")
	fs := store.NewFileStore(t.TempDir(), root)
	svc := incident.NewService(fs, incident.NewEngine())
	return New(svc).Routes()
}

func TestSearchLifecycle(t *testing.T) {
	handler := newTestServer(t)

	body := map[string]any{
		"event_id":         "EVT-E2E-1",
		"service":          "payments-api",
		"service_version":  "1.8.2",
		"interface":        "POST /v1/charge",
		"occurred_at":      "2026-11-25T10:00:00Z",
		"time_window_days": 90,
		"symptoms": []map[string]string{
			{"code": "SVC_TIMEOUT"},
			{"code": "DB_POOL_EXHAUSTED"},
		},
		"required_logs":  []string{"db.slow.log", "lease.audit.log"},
		"resource_id":    "res-db-pay-01",
		"analysis_notes": "线上 P1，先排查连接池",
	}
	raw, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/search", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("检索状态码异常: %d %s", rec.Code, rec.Body.String())
	}
	var result incident.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Evidence.RootCauseConfirmed {
		t.Fatal("缺日志场景绝不能确认根因")
	}
	if result.Evidence.Confidence != "low" || len(result.Evidence.MissingLogs) != 2 {
		t.Errorf("证据门控异常: %+v", result.Evidence)
	}
	if len(result.RecommendedSteps) == 0 {
		t.Error("应返回排查步骤")
	}
	if result.ReceiptID == "" || len(result.Groups) == 0 {
		t.Fatalf("回执 ID 与接口分组不应为空: %+v", result)
	}
	if len(result.CounterExamples) == 0 {
		t.Error("应包含同症不同根因/跨版本反例")
	}

	// 回执可通过 JSON 文件读回。
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/"+result.ReceiptID, nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("读取回执失败: %d", getRec.Code)
	}
	var receipt incident.Receipt
	if err := json.Unmarshal(getRec.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.AnalysisNotes != "线上 P1，先排查连接池" {
		t.Errorf("分析备注未持久化: %+v", receipt)
	}

	// 标记误匹配。
	flagBody, _ := json.Marshal(map[string]string{
		"receipt_id": result.ReceiptID,
		"case_id":    "INC-1077",
		"reason":     "v2 接口与本次 v1 事件无关",
	})
	flagReq := httptest.NewRequest(http.MethodPost, "/api/v1/mismatches", bytes.NewReader(flagBody))
	flagRec := httptest.NewRecorder()
	handler.ServeHTTP(flagRec, flagReq)
	if flagRec.Code != http.StatusCreated {
		t.Fatalf("误匹配标记失败: %d %s", flagRec.Code, flagRec.Body.String())
	}
}

func TestSearchValidation(t *testing.T) {
	handler := newTestServer(t)
	raw, _ := json.Marshal(map[string]any{"service": "payments-api"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/search", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("缺字段应返回 400，实际 %d", rec.Code)
	}
}

func TestReceiptNotFound(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/receipts/missing", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("不存在的回执应返回 404，实际 %d", rec.Code)
	}
}

func TestHealth(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("健康检查失败: %d", rec.Code)
	}
}
