// Package httpapi 暴露覆盖矩阵服务的 JSON HTTP 接口。
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"covergrid/internal/coverage"
	"covergrid/internal/delivery"
	"covergrid/internal/domain"
	"covergrid/internal/service"
	"covergrid/internal/store"
)

// Handler 持有路由与服务依赖。
type Handler struct {
	svc *service.Service
	mux *http.ServeMux
}

// New 构建路由。
func New(svc *service.Service) *Handler {
	h := &Handler{svc: svc, mux: http.NewServeMux()}
	h.routes()
	return h
}

// ServeHTTP 实现 http.Handler。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /healthz", h.health)

	h.mux.HandleFunc("POST /api/runs", h.ingestRun)
	h.mux.HandleFunc("GET /api/runs", h.listRuns)
	h.mux.HandleFunc("GET /api/runs/{id}", h.getRun)
	h.mux.HandleFunc("GET /api/runs/{id}/snapshot", h.getSnapshot)
	h.mux.HandleFunc("GET /api/runs/{id}/coverage", h.queryCoverage)
	h.mux.HandleFunc("GET /api/runs/{id}/sources", h.getSources)

	h.mux.HandleFunc("GET /api/coverage/latest", h.latestCoverage)
	h.mux.HandleFunc("GET /api/comparison", h.compare)

	h.mux.HandleFunc("POST /api/runs/{id}/plan", h.createPlan)
	h.mux.HandleFunc("GET /api/runs/{id}/plan", h.getPlan)

	h.mux.HandleFunc("POST /api/runs/{id}/deliveries", h.deliver)
	h.mux.HandleFunc("GET /api/deliveries", h.listDeliveries)
	h.mux.HandleFunc("GET /api/artifacts/{name}", h.getArtifact)
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) ingestRun(w http.ResponseWriter, _ *http.Request) {
	snap, run, err := h.svc.IngestRun()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"runId":          run.RunID,
		"snapshot":       snap,
		"candidateCount": len(run.Candidates),
	})
}

func (h *Handler) listRuns(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"runs": h.svc.ListRuns()})
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.GetRun(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) getSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := h.svc.GetSnapshot(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (h *Handler) queryCoverage(w http.ResponseWriter, r *http.Request) {
	filter, ok := filterFromRequest(w, r)
	if !ok {
		return
	}
	result, err := h.svc.QueryMatrix(r.PathValue("id"), filter)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) latestCoverage(w http.ResponseWriter, r *http.Request) {
	runs := h.svc.ListRuns()
	if len(runs) == 0 {
		writeError(w, http.StatusNotFound, errors.New("尚无任何运行，请先 POST /api/runs"))
		return
	}
	filter, ok := filterFromRequest(w, r)
	if !ok {
		return
	}
	result, err := h.svc.QueryMatrix(runs[len(runs)-1], filter)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) getSources(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.GetSourceReport(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) compare(w http.ResponseWriter, r *http.Request) {
	base := r.URL.Query().Get("base")
	target := r.URL.Query().Get("target")
	if base == "" || target == "" {
		writeError(w, http.StatusBadRequest, errors.New("查询参数 base 与 target 都是必填的运行编号"))
		return
	}
	report, err := h.svc.Compare(base, target)
	if err != nil {
		if errors.Is(err, coverage.ErrIncompatibleVersions) {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) createPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := h.svc.BuildPlan(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handler) getPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := h.svc.GetPlan(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) deliver(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("请求体必须是 JSON，且包含 kind 字段"))
		return
	}
	kind := domain.ArtifactKind(req.Kind)
	if !validKind(kind) {
		writeError(w, http.StatusBadRequest, errors.New("kind 必须是 coverage_snapshot、source_report 或 sampling_plan"))
		return
	}
	role := delivery.ParseRole(r.Header.Get("X-Role"))
	rec, err := h.svc.DeliverArtifact(role, r.PathValue("id"), kind)
	if err != nil {
		if errors.Is(err, delivery.ErrPermissionDenied) {
			writeJSON(w, http.StatusForbidden, rec)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *Handler) listDeliveries(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": h.svc.Deliveries()})
}

func (h *Handler) getArtifact(w http.ResponseWriter, r *http.Request) {
	data, info, err := h.svc.ReadArtifact(r.PathValue("name"))
	if err != nil {
		if errors.Is(err, delivery.ErrNotFound) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		if errors.Is(err, delivery.ErrIllegalName) {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", itoa(int(info.Size())))
	_, _ = w.Write(data)
}

func filterFromRequest(w http.ResponseWriter, r *http.Request) (coverage.Filter, bool) {
	q := map[string]string{}
	for key := range r.URL.Query() {
		q[key] = r.URL.Query().Get(key)
	}
	filter, ok := coverage.ParseFilter(q)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("存在未知的语言、任务或风险等级过滤值"))
		return coverage.Filter{}, false
	}
	return filter, true
}

func validKind(kind domain.ArtifactKind) bool {
	switch kind {
	case domain.ArtifactSnapshot, domain.ArtifactSources, domain.ArtifactPlan:
		return true
	default:
		return false
	}
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeError(w, http.StatusInternalServerError, err)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
