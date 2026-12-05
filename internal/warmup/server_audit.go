package warmup

import (
	"fmt"
	"io"
	"math"
	"net/http"
)

func (h *Handler) batches(w http.ResponseWriter, _ *http.Request) {
	batches, err := h.store.Batches()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, batches)
}

func (h *Handler) evictions(w http.ResponseWriter, _ *http.Request) {
	evictions, err := h.store.Evictions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, evictions)
}

func (h *Handler) cacheState(w http.ResponseWriter, _ *http.Request) {
	state, err := h.store.State()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) manualDecisions(w http.ResponseWriter, _ *http.Request) {
	decisions, err := h.store.ManualDecisions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, decisions)
}

func (h *Handler) automaticResults(w http.ResponseWriter, _ *http.Request) {
	results, err := h.store.AutomaticResults()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (h *Handler) recordManual(w http.ResponseWriter, r *http.Request) {
	var request manualRequest
	if err := decodeJSONBody(w, r, &request); err != nil {
		if err == io.EOF {
			err = fmt.Errorf("manual decision body is required")
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	request.RunID = firstNonEmpty(request.RunID)
	if request.RunID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("run_id is required"))
		return
	}
	if request.Budget < 0 || math.IsNaN(request.Budget) || math.IsInf(request.Budget, 0) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("budget must be a finite non-negative number"))
		return
	}
	modelVersion := request.ModelVersion
	if modelVersion == "" {
		snapshot, err := LoadSnapshot(h.mockPath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		modelVersion = snapshot.ModelVersion
	}
	if modelVersion == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("model_version is required"))
		return
	}
	selected := request.Selected
	if len(selected) == 0 {
		selected = request.Queries
	}
	decision, err := h.store.RecordManual(
		request.RunID,
		modelVersion,
		request.Budget,
		selected,
		request.Note,
	)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusCreated, decision)
}

func (h *Handler) reconcileQuery(w http.ResponseWriter, r *http.Request) {
	h.reconcile(w, r.URL.Query().Get("run_id"))
}

func (h *Handler) reconcilePath(w http.ResponseWriter, r *http.Request) {
	h.reconcile(w, r.PathValue("run_id"))
}

func (h *Handler) reconcile(w http.ResponseWriter, runID string) {
	if runID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("run_id is required"))
		return
	}
	result, err := h.store.Reconcile(runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusOK
	if result.Status == "not_found" {
		status = http.StatusNotFound
	}
	writeJSON(w, status, result)
}
