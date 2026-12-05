// Package api 把预算守卫暴露为 Go 1.24 标准库 net/http 服务。
// 所有预算强制都发生在 budget.Guard 内，HTTP 层只做编解码、状态码映射与审计读取。
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"budgetguard/internal/budget"
	"budgetguard/internal/mocktool"
)

// Server 持有守卫、本地 mock 与路由。
type Server struct {
	guard     *budget.Guard
	mock      *mocktool.Provider
	logger    *slog.Logger
	mux       *http.ServeMux
	startedAt time.Time
}

// NewServer 构造路由处理器。
func NewServer(guard *budget.Guard, mock *mocktool.Provider, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		guard:     guard,
		mock:      mock,
		logger:    logger,
		mux:       http.NewServeMux(),
		startedAt: time.Now(),
	}
	s.routes()
	return s.requestID(s.logging(s.recoverer(s.mux)))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleRoot)

	s.mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	s.mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)

	s.mux.HandleFunc("POST /api/v1/tasks/{id}/subtasks", s.handleCreateSubtask)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/subtasks/{sid}/invoke", s.handleInvoke)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/subtasks/{sid}/report", s.handleReport)

	s.mux.HandleFunc("POST /api/v1/tasks/{id}/pause", s.handlePause)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/resume", s.handleResume)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/finalize", s.handleFinalize)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/topup", s.handleTopUp)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/release", s.handleRelease)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/records", s.handleRecords)

	s.mux.HandleFunc("GET /api/v1/snapshots", s.handleSnapshots)
	s.mux.HandleFunc("GET /api/v1/overruns", s.handleOverruns)
	s.mux.HandleFunc("GET /api/v1/approvals", s.handleApprovals)

	s.mux.HandleFunc("GET /api/v1/mock/tools", s.handleMockTools)
	s.mux.HandleFunc("GET /api/v1/mock/executions", s.handleMockExecutions)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"service":  "budgetguard",
		"uptimeMs": time.Since(s.startedAt).Milliseconds(),
		"time":     time.Now().UTC(),
	})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeError(w, http.StatusNotFound, "not_found", "路径不存在: "+r.URL.Path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":     "budgetguard",
		"description": "按子任务累计 Token/时间/工具次数的预算守卫服务（Go 1.24 标准库）",
		"docs":        "见 README.md 的 HTTP 接口与场景说明",
		"endpoints": []string{
			"GET  /healthz",
			"POST /api/v1/tasks",
			"GET  /api/v1/tasks",
			"GET  /api/v1/tasks/{id}",
			"POST /api/v1/tasks/{id}/subtasks",
			"POST /api/v1/tasks/{id}/subtasks/{sid}/invoke",
			"POST /api/v1/tasks/{id}/subtasks/{sid}/report",
			"POST /api/v1/tasks/{id}/pause",
			"POST /api/v1/tasks/{id}/resume",
			"POST /api/v1/tasks/{id}/finalize",
			"POST /api/v1/tasks/{id}/topup",
			"POST /api/v1/tasks/{id}/release",
			"GET  /api/v1/tasks/{id}/records?kind=all",
			"GET  /api/v1/snapshots?taskId=",
			"GET  /api/v1/overruns?taskId=",
			"GET  /api/v1/approvals?taskId=",
			"GET  /api/v1/mock/tools",
			"GET  /api/v1/mock/executions",
		},
	})
}

// writeJSON 统一 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError 输出统一错误体。
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": message},
	})
}

// writeDomainError 把领域错误映射为 HTTP 响应。
func writeDomainError(w http.ResponseWriter, err error) {
	if ae, ok := budget.AsAPIError(err); ok {
		body := map[string]any{"error": ae}
		writeJSON(w, ae.Status, body)
		return
	}
	slog.Error("unhandled domain error", "err", err)
	writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
}

// decodeJSON 限制请求体大小并解码。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return &budget.APIError{Status: http.StatusBadRequest, Code: budget.CodeBadRequest, Message: "请求 JSON 解析失败: " + err.Error()}
	}
	return nil
}
