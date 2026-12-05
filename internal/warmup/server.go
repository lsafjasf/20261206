package warmup

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const defaultBudget = 5.0

// Handler exposes the cache warm-up service. Every request reloads the local
// access mock so frequency and latency changes are visible immediately.
type Handler struct {
	store    *Store
	mockPath string
	mux      *http.ServeMux
}

// NewHandler registers all service routes on a standard-library mux.
func NewHandler(store *Store, mockPath string) http.Handler {
	handler := &Handler{store: store, mockPath: mockPath, mux: http.NewServeMux()}
	handler.routes()
	return handler
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /", h.index)
	h.mux.HandleFunc("GET /healthz", h.health)
	h.mux.HandleFunc("GET /api/plan", h.plan)
	h.mux.HandleFunc("GET /api/priorities", h.plan)
	h.mux.HandleFunc("GET /api/queries", h.plan)
	h.mux.HandleFunc("POST /api/warmup", h.execute)
	h.mux.HandleFunc("POST /api/runs", h.execute)
	h.mux.HandleFunc("GET /api/batches", h.batches)
	h.mux.HandleFunc("GET /api/evictions", h.evictions)
	h.mux.HandleFunc("GET /api/cache", h.cacheState)
	h.mux.HandleFunc("GET /api/manual-decisions", h.manualDecisions)
	h.mux.HandleFunc("POST /api/manual-decisions", h.recordManual)
	h.mux.HandleFunc("GET /api/manual", h.manualDecisions)
	h.mux.HandleFunc("POST /api/manual", h.recordManual)
	h.mux.HandleFunc("GET /api/automatic-results", h.automaticResults)
	h.mux.HandleFunc("GET /api/automatic", h.automaticResults)
	h.mux.HandleFunc("GET /api/reconcile", h.reconcileQuery)
	h.mux.HandleFunc("GET /api/reconciliations/{run_id}", h.reconcilePath)
	h.mux.HandleFunc("GET /api/runs/{run_id}/reconciliation", h.reconcilePath)
}

type executionRequest struct {
	RunID        string   `json:"run_id"`
	ModelVersion string   `json:"model_version"`
	Budget       *float64 `json:"budget"`
}

type manualRequest struct {
	RunID        string   `json:"run_id"`
	ModelVersion string   `json:"model_version"`
	Budget       float64  `json:"budget"`
	Selected     []string `json:"selected"`
	Queries      []string `json:"queries"`
	Note         string   `json:"note"`
}

type executeResponse struct {
	WarmupPlan
	Selected []string       `json:"selected"`
	Skipped  []string       `json:"skipped"`
	Batch    ExecutionBatch `json:"batch"`
}

func (h *Handler) index(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service":  "cache warm-up planner",
		"mock":     h.mockPath,
		"data_dir": h.store.dir,
		"endpoints": []string{
			"GET /api/plan?model_version=v2&budget=5",
			"POST /api/warmup",
			"GET /api/batches",
			"GET /api/evictions",
			"POST /api/manual-decisions",
			"GET /api/reconcile?run_id=run-1",
		},
		"artifacts": []string{batchesFile, evictionsFile, manualFile, automaticFile, reconcileFile},
	})
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	inputs, err := h.readPlanInputs(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	plan, err := h.store.Plan(inputs.snapshot, inputs.modelVersion, inputs.budget, inputs.runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) execute(w http.ResponseWriter, r *http.Request) {
	var request executionRequest
	if r.Body != nil {
		if err := decodeJSONBody(w, r, &request); err != nil && err != io.EOF {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	inputs, err := h.resolveInputs(w, r, request.RunID, request.ModelVersion, request.Budget)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	plan, batch, err := h.store.Execute(inputs.snapshot, inputs.modelVersion, inputs.budget, inputs.runID)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusCreated, executeResponse{
		WarmupPlan: plan,
		Selected:   batch.Selected,
		Skipped:    batch.Skipped,
		Batch:      batch,
	})
}

type resolvedInputs struct {
	runID        string
	modelVersion string
	budget       float64
	snapshot     AccessSnapshot
}

func (h *Handler) readPlanInputs(w http.ResponseWriter, r *http.Request) (resolvedInputs, error) {
	var budget *float64
	if value := r.URL.Query().Get("budget"); value != "" {
		parsed, err := parseBudget(value)
		if err != nil {
			return resolvedInputs{}, err
		}
		budget = &parsed
	}
	return h.resolveInputs(w, r, r.URL.Query().Get("run_id"), r.URL.Query().Get("model_version"), budget)
}

func (h *Handler) resolveInputs(w http.ResponseWriter, r *http.Request, runID, modelVersion string, budget *float64) (resolvedInputs, error) {
	_ = w
	snapshot, err := LoadSnapshot(h.mockPath)
	if err != nil {
		return resolvedInputs{}, err
	}
	modelVersion = firstNonEmpty(modelVersion, r.URL.Query().Get("model_version"), snapshot.ModelVersion)
	if modelVersion == "" {
		return resolvedInputs{}, fmt.Errorf("model_version is required")
	}
	if budget != nil {
		if *budget < 0 || math.IsNaN(*budget) || math.IsInf(*budget, 0) {
			return resolvedInputs{}, fmt.Errorf("budget must be a finite non-negative number")
		}
	} else if value := r.URL.Query().Get("budget"); value != "" {
		parsed, err := parseBudget(value)
		if err != nil {
			return resolvedInputs{}, err
		}
		budget = &parsed
	}
	resolvedBudget := defaultBudget
	if budget != nil {
		resolvedBudget = *budget
	}
	runID = firstNonEmpty(runID, r.URL.Query().Get("run_id"))
	if runID == "" {
		runID = newRunID(time.Now().UTC())
	}
	return resolvedInputs{
		runID:        runID,
		modelVersion: modelVersion,
		budget:       resolvedBudget,
		snapshot:     snapshot,
	}, nil
}

func parseBudget(value string) (float64, error) {
	budget, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0, fmt.Errorf("invalid budget: %w", err)
	}
	if budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
		return 0, fmt.Errorf("budget must be a finite non-negative number")
	}
	return budget, nil
}

func newRunID(now time.Time) string {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err == nil {
		return "run-" + now.Format("20060102T150405Z") + "-" + hex.EncodeToString(random)
	}
	return fmt.Sprintf("run-%s-%d", now.Format("20060102T150405Z"), now.UnixNano())
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		if err == io.EOF {
			return io.EOF
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
