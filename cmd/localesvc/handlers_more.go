package main

import (
	"encoding/json"
	"net/http"

	"localesvc/internal/replay"
	"localesvc/internal/service"
)

func handleRecompute(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var scope service.RecomputeScope
		if err := json.NewDecoder(r.Body).Decode(&scope); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		report, err := svc.Recompute(scope)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if err := svc.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, report)
	}
}

func handleHistory(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		versions, err := svc.History(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "versions": versions})
	}
}

type replayRequest struct {
	CallerID  string `json:"callerId"`
	RunNumber string `json:"runNumber"`
}

func handleReplay(runner *replay.Runner, suite replay.Suite) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req replayRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if req.CallerID == "" || req.RunNumber == "" {
			writeError(w, http.StatusBadRequest, errEmpty("callerId and runNumber"))
			return
		}
		result, err := runner.Run(suite, req.CallerID, req.RunNumber)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		status := http.StatusOK
		if !result.Pass {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, result)
	}
}
