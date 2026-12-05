package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"reconcile/internal/domain"
	"reconcile/internal/reconcile"
)

// Handler 暴露版本化服务接口。
type Handler struct {
	svc      *reconcile.Service
	injector failureInjector
}

func NewHandler(svc *reconcile.Service) *Handler {
	return &Handler{svc: svc}
}

// Router 注册 v1 与 v2 两套并列接口。
func (h *Handler) Router() http.Handler {
	mux := http.NewServeMux()

	for _, version := range []string{"v1", "v2"} {
		v := version
		mux.HandleFunc("POST /api/"+v+"/tasks", h.submit(v))
		mux.HandleFunc("GET /api/"+v+"/tasks", h.listTasks(v))
		mux.HandleFunc("GET /api/"+v+"/tasks/{taskID}", h.getTask(v))
		mux.HandleFunc("POST /api/"+v+"/tasks/{taskID}/reconcile", h.reconcile(v))
		mux.HandleFunc("POST /api/"+v+"/reconcile/sweep", h.sweep(v))
		mux.HandleFunc("POST /api/"+v+"/conflicts/{conflictID}/decision", h.decide(v))
		mux.HandleFunc("GET /api/"+v+"/conflicts", h.listConflicts(v))
		mux.HandleFunc("GET /api/"+v+"/compensations", h.listCompensations(v))
	}
	mux.HandleFunc("POST /internal/callback", h.callback)
	h.registerAdmin(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

type submitBody struct {
	RequestID      string `json:"request_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (h *Handler) submit(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body submitBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
		if body.RequestID == "" || body.IdempotencyKey == "" {
			writeError(w, http.StatusBadRequest, "request_id and idempotency_key are required")
			return
		}
		result, err := h.svc.Submit(r.Context(), reconcile.SubmitRequest{
			RequestID:      body.RequestID,
			IdempotencyKey: body.IdempotencyKey,
			Version:        version,
		})
		if err != nil {
			switch {
			case errors.Is(err, reconcile.ErrDuplicateSubmission):
				writeError(w, http.StatusConflict, err.Error())
			case errors.Is(err, reconcile.ErrConflictPending):
				writeError(w, http.StatusConflict, err.Error())
			default:
				writeError(w, http.StatusBadGateway, err.Error())
			}
			return
		}
		writeJSON(w, http.StatusOK, h.taskView(version, result.Task, result.Replay))
	}
}

func (h *Handler) listTasks(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tasks := h.svc.ListTasks()
		views := make([]taskView, 0, len(tasks))
		for _, t := range tasks {
			views = append(views, h.taskView(version, t, false))
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": version, "tasks": views})
	}
}

func (h *Handler) getTask(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		task, err := h.svc.GetTask(r.PathValue("taskID"))
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, h.taskView(version, task, false))
	}
}

func (h *Handler) reconcile(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		report, err := h.svc.Reconcile(r.Context(), r.PathValue("taskID"))
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
	}
}

func (h *Handler) sweep(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reports, err := h.svc.Sweep(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": version, "reports": reports})
	}
}

type decisionBody struct {
	Decision string `json:"decision"`
	Operator string `json:"operator"`
	Note     string `json:"note"`
}

func (h *Handler) decide(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body decisionBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
		task, err := h.svc.Decide(r.Context(), reconcile.DecisionRequest{
			ConflictID: r.PathValue("conflictID"),
			Decision:   domain.Decision(body.Decision),
			Operator:   body.Operator,
			Note:       body.Note,
		})
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, reconcile.ErrConflictNotFound) {
				status = http.StatusNotFound
			}
			writeError(w, status, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, h.taskView(version, task, false))
	}
}
