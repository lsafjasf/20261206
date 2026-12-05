// Package api exposes the migration simulation over HTTP using only the Go
// standard library.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime"
	"time"

	"vectormigrate/internal/migrate"
)

// Server wires the orchestrator to an http.ServeMux.
type Server struct {
	orch *migrate.Orchestrator
	mux  *http.ServeMux
}

// New creates the API server and registers routes.
func New(orch *migrate.Orchestrator) *Server {
	s := &Server{orch: orch, mux: http.NewServeMux()}
	s.registerRoutes()
	return s
}

// Handler returns the logging-wrapped router.
func (s *Server) Handler() http.Handler {
	return loggingMiddleware(s.mux)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleRoot)

	s.mux.HandleFunc("POST /api/mock/load", s.handleMockLoad)
	s.mux.HandleFunc("GET /api/index/compare", s.handleIndexCompare)
	s.mux.HandleFunc("GET /api/index/{version}", s.handleIndexDetail)

	s.mux.HandleFunc("POST /api/migration/plan", s.handlePlan)
	s.mux.HandleFunc("POST /api/migration/run", s.handleRun)
	s.mux.HandleFunc("POST /api/migration/retry", s.handleRetry)
	s.mux.HandleFunc("POST /api/migration/cutover", s.handleCutover)
	s.mux.HandleFunc("POST /api/migration/rollback", s.handleRollback)
	s.mux.HandleFunc("POST /api/migration/reset", s.handleReset)
	s.mux.HandleFunc("GET /api/migration/state", s.handleState)

	s.mux.HandleFunc("POST /api/query", s.handleQuery)
	s.mux.HandleFunc("POST /api/query/workload", s.handleWorkload)
	s.mux.HandleFunc("POST /api/simulation/lifecycle", s.handleLifecycle)

	s.mux.HandleFunc("GET /api/artifacts", s.handleListArtifacts)
	s.mux.Handle("GET /artifacts/", http.StripPrefix("/artifacts/", http.FileServer(http.Dir(s.orch.DataDir()))))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	view := s.orch.StateView()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"service":       "vector-index-migration",
		"taskUid":       migrate.LifecycleUID,
		"go":            runtime.Version(),
		"activeVersion": view.ActiveVersion,
		"phase":         view.Phase,
		"runId":         view.RunID,
		"time":          time.Now().UTC(),
		"artifactsDir":  s.orch.DataDir(),
	})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeFault(w, http.StatusNotFound, &migrate.Fault{Code: "not_found", Status: 404, Message: r.URL.Path})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":     "vector-index-migration",
		"description": "Simulates shard migration, query latency and rollback window before vector index expansion.",
		"endpoints": []string{
			"GET  /api/health",
			"POST /api/mock/load",
			"GET  /api/index/compare",
			"GET  /api/index/{old|new|v1|v2}",
			"POST /api/migration/plan",
			"POST /api/migration/run",
			"POST /api/migration/retry",
			"POST /api/migration/cutover",
			"POST /api/migration/rollback",
			"POST /api/migration/reset",
			"GET  /api/migration/state",
			"POST /api/query",
			"POST /api/query/workload",
			"POST /api/simulation/lifecycle",
			"GET  /api/artifacts",
			"GET  /artifacts/*.json",
		},
	})
}

func (s *Server) handleMockLoad(w http.ResponseWriter, _ *http.Request) {
	manifest, inventory, err := s.orch.ReloadMock()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"loaded": true, "manifest": manifest, "inventory": inventory})
}

func (s *Server) handleIndexCompare(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.orch.Comparison())
}

func (s *Server) handleIndexDetail(w http.ResponseWriter, r *http.Request) {
	cmp := s.orch.Comparison()
	switch r.PathValue("version") {
	case "old", "v1":
		writeJSON(w, http.StatusOK, cmp.Old)
	case "new", "v2":
		writeJSON(w, http.StatusOK, cmp.New)
	default:
		writeFault(w, http.StatusNotFound, &migrate.Fault{Code: "unknown_version", Status: 404, Message: "version must be old/v1 or new/v2"})
	}
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req migrate.PlanRequest
	if err := decodeBody(r, &req); err != nil {
		writeFault(w, http.StatusBadRequest, &migrate.Fault{Code: "invalid_request", Status: 400, Message: err.Error()})
		return
	}
	plan, err := s.orch.Plan(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleRun(w http.ResponseWriter, _ *http.Request) {
	result, err := s.orch.Run()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRetry(w http.ResponseWriter, _ *http.Request) {
	result, err := s.orch.Retry()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (s *Server) handleCutover(w http.ResponseWriter, r *http.Request) {
	var body reasonBody
	_ = decodeBody(r, &body)
	view, err := s.orch.Cutover(body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var body reasonBody
	_ = decodeBody(r, &body)
	view, err := s.orch.Rollback(body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleReset(w http.ResponseWriter, _ *http.Request) {
	if err := s.orch.Reset(); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.orch.StateView())
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.orch.StateView())
}

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req migrate.QueryRequest
	if err := decodeBody(r, &req); err != nil {
		writeFault(w, http.StatusBadRequest, &migrate.Fault{Code: "invalid_request", Status: 400, Message: err.Error()})
		return
	}
	result := s.orch.EvaluateQuery(req)
	writeJSON(w, migrate.ResultHTTPStatus(result), result)
}

func (s *Server) handleWorkload(w http.ResponseWriter, r *http.Request) {
	var req migrate.WorkloadRequest
	if err := decodeBody(r, &req); err != nil {
		writeFault(w, http.StatusBadRequest, &migrate.Fault{Code: "invalid_request", Status: 400, Message: err.Error()})
		return
	}
	report, err := s.orch.RunWorkload(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleLifecycle(w http.ResponseWriter, r *http.Request) {
	var cfg migrate.LifecycleConfig
	if err := decodeBody(r, &cfg); err != nil {
		writeFault(w, http.StatusBadRequest, &migrate.Fault{Code: "invalid_request", Status: 400, Message: err.Error()})
		return
	}
	report, err := s.orch.RunLifecycle(cfg)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, _ *http.Request) {
	files, err := s.orch.ListArtifacts()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": s.orch.DataDir(), "files": files})
}

func decodeBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var fault *migrate.Fault
	if errors.As(err, &fault) {
		writeFault(w, fault.Status, fault)
		return
	}
	writeFault(w, http.StatusInternalServerError, &migrate.Fault{Code: "internal", Status: 500, Message: err.Error()})
}

func writeFault(w http.ResponseWriter, status int, f *migrate.Fault) {
	writeJSON(w, status, map[string]any{"error": f})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
	})
}
