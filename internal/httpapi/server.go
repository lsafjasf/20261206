package httpapi

import (
	"log"
	"net/http"
	"time"

	"regionpolicy/internal/engine"
)

const serviceName = "regionpolicy"
const apiVersion = "v1"

type Server struct {
	service engine.PolicyService
	logger  *log.Logger
	now     func() time.Time
}

func New(service engine.PolicyService, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.Default()
	}
	return &Server{service: service, logger: logger, now: time.Now}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/policies", s.handleListPolicies)
	mux.HandleFunc("GET /api/v1/policies/{policyId}", s.handleGetPolicy)
	mux.HandleFunc("GET /api/v1/policies/{policyId}/scopes", s.handleScopes)
	mux.HandleFunc("POST /api/v1/retrieve", s.handleRetrieve)
	mux.HandleFunc("POST /api/v1/compare", s.handleCompare)
	mux.HandleFunc("POST /api/v1/policies/{policyId}/versions", s.handleAddVersion)
	mux.HandleFunc("GET /api/v1/snapshots", s.handleListSnapshots)
	mux.HandleFunc("GET /api/v1/snapshots/{snapshotId}", s.handleGetSnapshot)
	mux.HandleFunc("GET /api/v1/conflicts", s.handleListConflicts)
	mux.HandleFunc("GET /api/v1/conflicts/{conflictId}", s.handleGetConflict)
	mux.HandleFunc("POST /api/v1/conflicts/{conflictId}/resolve", s.handleResolveConflict)
	return s.logging(mux)
}

func (s *Server) ListenAndServe(addr string) error {
	server := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.logger.Printf("regionpolicy 服务监听 http://%s ；API 版本 %s", addr, apiVersion)
	return server.ListenAndServe()
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := s.now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.logger.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), recorder.status, time.Since(started).Round(time.Millisecond))
	})
}
