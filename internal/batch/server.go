package batch

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Handler is the checkpointed acceptance entry for batch submissions.
func Handler(o *Orchestrator) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /batches", func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		cp, err := o.Submit(req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrBatchExists) {
				status = http.StatusConflict
			}
			writeErr(w, status, err)
			return
		}
		writeJSON(w, http.StatusAccepted, cp)
	})
	mux.HandleFunc("GET /batches/{id}", func(w http.ResponseWriter, r *http.Request) {
		cp, err := o.Checkpoint(r.PathValue("id"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, http.StatusOK, cp)
	})
	mux.HandleFunc("POST /batches/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		cp, err := o.Retry(r.PathValue("id"))
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrBatchNotFound) {
				status = http.StatusNotFound
			} else if errors.Is(err, ErrBatchRunning) {
				status = http.StatusConflict
			}
			writeErr(w, status, err)
			return
		}
		writeJSON(w, http.StatusAccepted, cp)
	})
	mux.HandleFunc("POST /batches/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := o.Cancel(r.PathValue("id")); err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "canceling"})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
