package api

import (
	"encoding/json"
	"net/http"
)

// failureInjector 由 mock 外部系统实现，用于演示恢复后外部已失败的场景。
type failureInjector interface {
	MarkFailed(requestID, idemKey string)
}

// SetFailureInjector 注入 mock 故障能力，供内部运维端点使用。
func (h *Handler) SetFailureInjector(inj failureInjector) {
	h.injector = inj
}

type injectBody struct {
	RequestID      string `json:"request_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

// registerAdmin 注册内部演示端点；未注入 mock 时不暴露。
func (h *Handler) registerAdmin(mux *http.ServeMux) {
	if h.injector == nil {
		return
	}
	mux.HandleFunc("POST /internal/mock/mark-failed", func(w http.ResponseWriter, r *http.Request) {
		var body injectBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
		h.injector.MarkFailed(body.RequestID, body.IdempotencyKey)
		writeJSON(w, http.StatusOK, map[string]string{"status": "marked failed"})
	})
}
