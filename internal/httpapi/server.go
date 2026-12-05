// Package httpapi exposes the review gate over net/http using only the Go
// standard library.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"

	"reviewgate/internal/gate"
	"reviewgate/internal/model"
	"reviewgate/internal/store"
)

// Server binds the gate service to a JSON HTTP API.
type Server struct {
	svc     *gate.Service
	dataDir string
	mux     *http.ServeMux
}

// New creates a server. dataDir is where POST /api/archive writes its JSON.
func New(svc *gate.Service, dataDir string) *Server {
	s := &Server{svc: svc, dataDir: dataDir, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/rubric", s.handleRubric)
	s.mux.HandleFunc("GET /api/calibration", s.handleCalibration)
	s.mux.HandleFunc("GET /api/versions", s.handleVersions)
	s.mux.HandleFunc("POST /api/versions", s.handleCreateVersion)
	s.mux.HandleFunc("GET /api/samples", s.handleSamples)
	s.mux.HandleFunc("GET /api/runs", s.handleRuns)
	s.mux.HandleFunc("POST /api/shadow-runs", s.handleShadowRun)
	s.mux.HandleFunc("GET /api/shadow-runs/{id}", s.handleRun)
	s.mux.HandleFunc("GET /api/receipts", s.handleReceipts)
	s.mux.HandleFunc("GET /api/reviews", s.handleReviews)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/rollback-points", s.handleRollbackPoints)
	s.mux.HandleFunc("POST /api/versions/{id}/activate", s.handleActivate)
	s.mux.HandleFunc("POST /api/archive", s.handleArchive)
}

type shadowRequest struct {
	BaseVersionID      string `json:"base_version_id"`
	CandidateVersionID string `json:"candidate_version_id"`
	Actor              string `json:"actor"`
}

func (s *Server) handleShadowRun(w http.ResponseWriter, r *http.Request) {
	var req shadowRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.BaseVersionID == "" || req.CandidateVersionID == "" {
		writeError(w, http.StatusBadRequest, "base_version_id and candidate_version_id are required")
		return
	}
	if req.Actor == "" {
		req.Actor = "api"
	}
	run, queue, rollback, event, err := s.svc.ShadowRun(req.BaseVersionID, req.CandidateVersionID, req.Actor)
	if err != nil {
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"run":            run,
		"review_queue":   queue,
		"rollback_point": rollback,
		"event":          event,
	})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	run, ok := s.svc.Run(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "shadow run not found")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleRuns(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"runs": s.svc.Runs()})
}

func (s *Server) handleReceipts(w http.ResponseWriter, r *http.Request) {
	runID := r.URL.Query().Get("run_id")
	if runID == "" {
		receipts := make([]model.Receipt, 0)
		for _, run := range s.svc.Runs() {
			receipts = append(receipts, run.Receipts...)
		}
		writeJSON(w, http.StatusOK, map[string]any{"receipts": receipts})
		return
	}
	run, ok := s.svc.Run(runID)
	if !ok {
		writeError(w, http.StatusNotFound, "shadow run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": run.Receipts})
}

func (s *Server) handleReviews(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"reviews": s.svc.Reviews()})
}

func (s *Server) handleEvents(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": s.svc.Events()})
}

func (s *Server) handleRollbackPoints(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rollback_points": s.svc.RollbackPoints()})
}

func (s *Server) handleVersions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"versions": s.svc.Versions()})
}

func (s *Server) handleCreateVersion(w http.ResponseWriter, r *http.Request) {
	var version model.PromptVersion
	if err := decodeJSON(w, r, &version); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if version.ID == "" {
		writeError(w, http.StatusBadRequest, "version id is required")
		return
	}
	if _, exists := s.svc.Version(version.ID); exists {
		writeError(w, http.StatusConflict, "prompt version already exists")
		return
	}
	if version.Status != "" && version.Status != model.StatusShadow {
		writeError(w, http.StatusConflict, "new prompt versions must start in shadow status")
		return
	}
	version.Status = model.StatusShadow
	s.svc.AddVersion(version)
	writeJSON(w, http.StatusCreated, version)
}

func (s *Server) handleSamples(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"samples": s.svc.Samples()})
}

func (s *Server) handleRubric(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Rubric())
}

func (s *Server) handleCalibration(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Calibration())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Actor string `json:"actor"`
	}
	_ = decodeJSON(w, r, &req)
	if req.Actor == "" {
		req.Actor = "api"
	}
	err := s.svc.Activate(r.PathValue("id"), req.Actor)
	if err != nil {
		switch {
		case errors.Is(err, gate.ErrVersionNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			writeError(w, http.StatusConflict, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "active"})
}

func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Actor string `json:"actor"`
		Role  string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Role == "" {
		writeError(w, http.StatusForbidden, "role is required for archive")
		return
	}
	if req.Actor == "" {
		req.Actor = "api"
	}
	archive := s.svc.Archive(req.Actor)
	path := filepath.Join(s.dataDir, "archive.json")
	if _, err := store.WriteArchive(path, &archive, req.Role); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, archive)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	return nil
}

func writeGateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gate.ErrVersionNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, gate.ErrCandidateNotShadow), errors.Is(err, gate.ErrBaseNotHistorical),
		errors.Is(err, gate.ErrSameVersion):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
