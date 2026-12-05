package prov

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Handler exposes the provenance service as a JSON HTTP API.
func Handler(svc *Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /artifacts", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID         string `json:"id"`
			Version    int    `json:"version"`
			ContentB64 string `json:"contentBase64"`
		}
		if !decode(w, r, &req) {
			return
		}
		content, err := base64.StdEncoding.DecodeString(req.ContentB64)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		a, err := svc.RegisterArtifact(req.ID, req.Version, content)
		respond(w, a, err)
	})
	mux.HandleFunc("DELETE /artifacts/{id}/{version}", func(w http.ResponseWriter, r *http.Request) {
		v, err := strconv.Atoi(r.PathValue("version"))
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		err = svc.DeleteArtifact(r.PathValue("id"), v)
		switch {
		case errors.Is(err, ErrTaskDependency):
			fail(w, http.StatusConflict, err)
		case err != nil:
			fail(w, http.StatusNotFound, err)
		default:
			writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
		}
	})
	mux.HandleFunc("POST /executions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TaskID   string        `json:"taskId"`
			Refs     []ArtifactRef `json:"refs"`
			Evidence *Evidence     `json:"evidence"`
		}
		if !decode(w, r, &req) {
			return
		}
		ex, err := svc.RecordExecution(req.TaskID, req.Refs, req.Evidence)
		respond(w, ex, err)
	})
	mux.HandleFunc("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		var t Task
		if !decode(w, r, &t) {
			return
		}
		respond(w, t, svc.RegisterTask(t))
	})
	mux.HandleFunc("POST /replay", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ExecutionID string `json:"executionId"`
			ArtifactID  string `json:"artifactId"`
			Version     int    `json:"version"`
			ContentB64  string `json:"contentBase64"`
		}
		if !decode(w, r, &req) {
			return
		}
		content, err := base64.StdEncoding.DecodeString(req.ContentB64)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		rcpt, err := svc.Replay(req.ExecutionID, req.ArtifactID, req.Version, content)
		respond(w, rcpt, err)
	})
	mux.HandleFunc("GET /graph", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.Graph())
	})
	mux.HandleFunc("POST /snapshots", func(w http.ResponseWriter, r *http.Request) {
		snap, err := svc.Snapshot()
		respond(w, snap, err)
	})
	mux.HandleFunc("GET /reports/missing-evidence", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.MissingEvidence()
		respond(w, out, err)
	})
	mux.HandleFunc("GET /reports/version-relations", func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.RelationsReport()
		respond(w, out, err)
	})
	mux.HandleFunc("POST /operations", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Kind  string `json:"kind"`
			Total int    `json:"total"`
		}
		if !decode(w, r, &req) {
			return
		}
		op, err := svc.StartOperation(req.Kind, req.Total)
		respond(w, op, err)
	})
	mux.HandleFunc("POST /operations/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		step, _ := strconv.Atoi(r.URL.Query().Get("step"))
		op, err := svc.Resume(r.PathValue("id"), step)
		respond(w, op, err)
	})
	mux.HandleFunc("POST /operations/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		op, err := svc.Pause(r.PathValue("id"))
		respond(w, op, err)
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func respond(w http.ResponseWriter, v any, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.Is(err, ErrVersionConflict), errors.Is(err, ErrTaskDependency):
		fail(w, http.StatusConflict, err)
	case errors.Is(err, ErrUnknownArtifact):
		fail(w, http.StatusNotFound, err)
	case strings.Contains(err.Error(), "permissions deny"):
		fail(w, http.StatusForbidden, err)
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
