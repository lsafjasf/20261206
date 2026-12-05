// Package api exposes the design-spec retrieval service over net/http using
// only the Go standard library.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"runtime"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/pipeline"
	"designspec/internal/recheck"
	"designspec/internal/retrieve"
	"designspec/internal/trace"
	"designspec/internal/validate"
)

// Server wires the corpus and services to HTTP handlers.
type Server struct {
	Dataset     *domain.Dataset
	Retrieval   *retrieve.Service
	ArtifactDir string
}

// New creates an HTTP server. ArtifactDir may be empty (build endpoint then
// returns the snapshot document without writing files).
func New(ds *domain.Dataset, artifactDir string) *Server {
	return &Server{Dataset: ds, Retrieval: retrieve.NewService(ds), ArtifactDir: artifactDir}
}

// Handler builds the routed mux with logging and recovery.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/components", s.handleComponents)
	mux.HandleFunc("GET /api/v1/components/{id}", s.handleComponent)
	mux.HandleFunc("GET /api/v1/retrieve", s.handleRetrieve)
	mux.HandleFunc("GET /api/v1/platform-diff", s.handlePlatformDiff)
	mux.HandleFunc("GET /api/v1/pages/recheck", s.handleRecheck)
	mux.HandleFunc("GET /api/v1/validate/drafts", s.handleValidateDrafts)
	mux.HandleFunc("GET /api/v1/validate/snapshots", s.handleValidateSnapshots)
	mux.HandleFunc("GET /api/v1/snapshot", s.handleSnapshotGet)
	mux.HandleFunc("POST /api/v1/snapshots/build", s.handleSnapshotBuild)
	return logging(recoverer(mux))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "service": "designspec-retrieval",
		"go_version": runtime.Version(), "stdlib_only": true,
		"components": len(s.Dataset.Components), "evidence": len(s.Dataset.Evidence),
	})
}

func (s *Server) handleComponents(w http.ResponseWriter, r *http.Request) {
	type componentView struct {
		domain.Component
		Versions []string `json:"versions"`
	}
	views := make([]componentView, 0, len(s.Dataset.Components))
	for _, c := range s.Dataset.Components {
		views = append(views, componentView{Component: c, Versions: dataset.VersionsOfComponent(s.Dataset, c.ComponentID)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"components": views})
}

func (s *Server) handleComponent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, c := range s.Dataset.Components {
		if c.ComponentID == id {
			writeJSON(w, http.StatusOK, map[string]any{
				"component": c, "versions": dataset.VersionsOfComponent(s.Dataset, id),
			})
			return
		}
	}
	writeError(w, http.StatusNotFound, "unknown_component_id", id)
}

func (s *Server) handleRetrieve(w http.ResponseWriter, r *http.Request) {
	q, asOf, err := parseRetrieveQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	q.AsOf = asOf
	tr := trace.New("http-" + traceID(r))
	res, err := s.Retrieval.Retrieve(q, tr)
	if err != nil {
		if errors.Is(err, domain.ErrUnknownComponent) {
			writeError(w, http.StatusNotFound, "unknown_component_id", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "retrieve_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePlatformDiff(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("component_id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing_component_id", "component_id query parameter is required")
		return
	}
	pd, err := s.Retrieval.PlatformDiff(id, r.URL.Query().Get("version"))
	if err != nil {
		if errors.Is(err, domain.ErrUnknownComponent) {
			writeError(w, http.StatusNotFound, "unknown_component_id", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "platform_diff_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pd)
}

func (s *Server) handleRecheck(w http.ResponseWriter, r *http.Request) {
	componentID := r.URL.Query().Get("component_id")
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if componentID == "" || from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "missing_params", "component_id, from and to are required")
		return
	}
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_as_of", err.Error())
		return
	}
	rep, err := recheck.Build(s.Dataset, s.Retrieval, componentID, from, to, asOf)
	if err != nil {
		if errors.Is(err, domain.ErrUnknownComponent) {
			writeError(w, http.StatusNotFound, "unknown_component_id", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "recheck_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleValidateDrafts(w http.ResponseWriter, r *http.Request) {
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_as_of", err.Error())
		return
	}
	rep := validate.New(s.Dataset, asOf).Run()
	writeJSON(w, http.StatusOK, rep.Drafts)
}

func (s *Server) handleValidateSnapshots(w http.ResponseWriter, r *http.Request) {
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_as_of", err.Error())
		return
	}
	rep := validate.New(s.Dataset, asOf).Run()
	writeJSON(w, http.StatusOK, rep.VersionSnapshots)
}

func (s *Server) handleSnapshotGet(w http.ResponseWriter, r *http.Request) {
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_as_of", err.Error())
		return
	}
	out, err := pipeline.Run(s.Dataset, pipeline.Options{AsOf: asOf})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "pipeline_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out.Document)
}

func (s *Server) handleSnapshotBuild(w http.ResponseWriter, r *http.Request) {
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_as_of", err.Error())
		return
	}
	dir := s.ArtifactDir
	if v := r.URL.Query().Get("artifact_dir"); v != "" {
		dir = v
	}
	out, err := pipeline.Run(s.Dataset, pipeline.Options{AsOf: asOf, ArtifactDir: dir, WriteTrace: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "pipeline_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "snapshot": out.Document,
		"snapshot_path": out.SnapshotRec.Path, "snapshot_sha256": out.SnapshotRec.SHA256,
		"sidecar_path": out.SidecarPath, "trace_path": out.TracePath,
		"artifacts": out.Artifacts,
	})
}

func parseRetrieveQuery(r *http.Request) (retrieve.Query, time.Time, error) {
	q := retrieve.Query{
		ComponentID: r.URL.Query().Get("component_id"),
		Platform:    r.URL.Query().Get("platform"),
		Version:     r.URL.Query().Get("version"),
	}
	asOf, err := domain.ParseDate(r.URL.Query().Get("as_of"))
	if err != nil {
		return q, time.Time{}, err
	}
	return q, asOf, nil
}

func traceID(r *http.Request) string {
	if v := r.Header.Get("X-Trace-Id"); v != "" {
		return v
	}
	return "http-" + r.URL.Query().Get("component_id") + "-" + time.Now().Format("150405")
}

type errorBody struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{OK: false, Error: msg, Code: code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d in %s", r.Method, r.URL.RequestURI(), sw.status, time.Since(start).Round(time.Millisecond))
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v", rec)
				writeError(w, http.StatusInternalServerError, "internal_panic", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
