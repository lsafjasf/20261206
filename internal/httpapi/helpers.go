package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"regionpolicy/internal/domain"
)

type errorBody struct {
	Error   string `json:"error"`
	Code    string `json:"code,omitempty"`
	Details string `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, logger *log.Logger, err error) {
	var validation *domain.ValidationError
	var notFound *domain.NotFoundError
	switch {
	case errors.As(err, &validation):
		writeJSON(w, http.StatusBadRequest, errorBody{Error: validation.Error(), Code: "validation_error"})
		return
	case errors.As(err, &notFound):
		writeJSON(w, http.StatusNotFound, errorBody{Error: notFound.Error(), Code: "not_found"})
		return
	default:
		logger.Printf("请求处理失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "服务内部错误", Code: "internal_error"})
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorBody{Error: "请求体不能为空", Code: "empty_body"})
		} else {
			writeJSON(w, http.StatusBadRequest, errorBody{Error: "JSON 解析失败: " + err.Error(), Code: "invalid_json"})
		}
		return false
	}
	return true
}

func queryDate(r *http.Request) string {
	return r.URL.Query().Get("date")
}
