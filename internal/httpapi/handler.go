package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"incidentkb/internal/incident"
)

// Handler 暴露事故知识检索的 HTTP 接口，仅使用标准库 net/http。
type Handler struct {
	svc *incident.Service
}

func New(svc *incident.Service) *Handler {
	return &Handler{svc: svc}
}

// Routes 注册路由，Go 1.22+ 支持带方法的路径模式。
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("POST /api/v1/incidents/search", h.search)
	mux.HandleFunc("GET /api/v1/receipts/{id}", h.getReceipt)
	mux.HandleFunc("GET /api/v1/receipts", h.listReceipts)
	mux.HandleFunc("POST /api/v1/mismatches", h.flagMismatch)
	mux.HandleFunc("GET /api/v1/cases", h.listCases)
	return mux
}

type searchBody struct {
	incident.SearchRequest
	AnalysisNotes string `json:"analysis_notes"`
}

type mismatchBody struct {
	ReceiptID string `json:"receipt_id"`
	CaseID    string `json:"case_id"`
	Reason    string `json:"reason"`
}

type errorBody struct {
	Error string `json:"error"`
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	var body searchBody
	if err := decode(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
		return
	}
	if body.Service == "" || body.ServiceVersion == "" || len(body.Symptoms) == 0 {
		writeJSON(w, http.StatusBadRequest, errorBody{
			Error: "service、service_version 与 symptoms 为必填项",
		})
		return
	}
	result, err := h.svc.Search(body.SearchRequest, body.AnalysisNotes)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) getReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	receipt, err := h.svc.GetReceipt(id)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "不存在") {
			status = http.StatusNotFound
		}
		writeJSON(w, status, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (h *Handler) listReceipts(w http.ResponseWriter, _ *http.Request) {
	ids, err := h.svc.ListReceipts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipt_ids": ids})
}

func (h *Handler) flagMismatch(w http.ResponseWriter, r *http.Request) {
	var body mismatchBody
	if err := decode(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
		return
	}
	if body.CaseID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "case_id 为必填项"})
		return
	}
	flag, err := h.svc.FlagMismatch(body.ReceiptID, body.CaseID, body.Reason)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, flag)
}

func (h *Handler) listCases(w http.ResponseWriter, _ *http.Request) {
	cases, err := h.svc.Cases()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cases": cases})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
