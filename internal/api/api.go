// Package api exposes the reconciliation service over HTTP using only the
// Go standard library.
package api

import (
	"embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"idemprecon/internal/downstream"
	"idemprecon/internal/model"
	"idemprecon/internal/service"
)

//go:embed static
var staticFS embed.FS

// Server holds HTTP dependencies.
type Server struct {
	svc *service.Service
	ds  *downstream.Client
	mux *http.ServeMux
}

// NewServer wires routes.
func NewServer(svc *service.Service, ds *downstream.Client) *Server {
	s := &Server{svc: svc, ds: ds, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /v1/leases", s.handleAcquire)
	s.mux.HandleFunc("POST /v1/leases/renew", s.handleRenew)
	s.mux.HandleFunc("POST /v1/effects", s.handleSubmit)
	s.mux.HandleFunc("POST /v1/reconcile", s.handleReconcile)
	s.mux.HandleFunc("POST /v1/compensate", s.handleCompensate)
	s.mux.HandleFunc("GET /v1/records/{key}", s.handleGet)
	s.mux.HandleFunc("GET /v1/status.json", s.handleStatusJSON)
	s.mux.HandleFunc("GET /status", s.handleStatusPage)
	s.mux.HandleFunc("POST /v1/mock/behavior", s.handleBehavior)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return logRequests(s.mux)
}

type acquireBody struct {
	Key       string `json:"key"`
	AgentID   string `json:"agentId"`
	RequestID string `json:"requestId"`
	Address   string `json:"address"`
}

func (s *Server) handleAcquire(w http.ResponseWriter, r *http.Request) {
	var b acquireBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.svc.AcquireLease(service.AcquireRequest{
		Key: b.Key, AgentID: b.AgentID, RequestID: b.RequestID, Address: b.Address,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec, "lease": rec.Lease})
}

type renewBody struct {
	Key          string `json:"key"`
	FencingToken int64  `json:"fencingToken"`
	AgentID      string `json:"agentId"`
	RequestID    string `json:"requestId"`
}

func (s *Server) handleRenew(w http.ResponseWriter, r *http.Request) {
	var b renewBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.svc.RenewLease(service.RenewRequest{
		Key: b.Key, FencingToken: b.FencingToken, AgentID: b.AgentID, RequestID: b.RequestID,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec, "lease": rec.Lease})
}

type submitBody struct {
	Key          string         `json:"key"`
	Action       string         `json:"action"`
	Params       map[string]any `json:"params"`
	FencingToken int64          `json:"fencingToken"`
	AgentID      string         `json:"agentId"`
	RequestID    string         `json:"requestId"`
	Address      string         `json:"address"`
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	var b submitBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.svc.Submit(service.SubmitRequest{
		Key: b.Key, Action: b.Action, Params: b.Params,
		FencingToken: b.FencingToken, AgentID: b.AgentID,
		RequestID: b.RequestID, Address: b.Address,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

type reconcileBody struct {
	Key          string `json:"key"`
	FencingToken int64  `json:"fencingToken"`
	AgentID      string `json:"agentId"`
	RequestID    string `json:"requestId"`
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	var b reconcileBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.svc.Reconcile(service.ReconcileRequest{
		Key: b.Key, FencingToken: b.FencingToken,
		AgentID: b.AgentID, RequestID: b.RequestID,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) handleCompensate(w http.ResponseWriter, r *http.Request) {
	var b reconcileBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.svc.Compensate(service.ReconcileRequest{
		Key: b.Key, FencingToken: b.FencingToken,
		AgentID: b.AgentID, RequestID: b.RequestID,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	rec, err := s.svc.Get(r.PathValue("key"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) handleStatusJSON(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.StatusBoard())
}

type behaviorBody struct {
	Key      string `json:"key"`
	Behavior string `json:"behavior"`
}

func (s *Server) handleBehavior(w http.ResponseWriter, r *http.Request) {
	var b behaviorBody
	if err := decode(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(b.Key) == "" {
		writeError(w, errors.New("key is required"))
		return
	}
	s.ds.SetBehavior(b.Key, downstream.Behavior(b.Behavior))
	writeJSON(w, http.StatusOK, map[string]string{"key": b.Key, "behavior": b.Behavior})
}

func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmtInvalid(err)
	}
	return nil
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rw.status, time.Since(start).Round(time.Microsecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	status := httpStatus(err)
	writeJSON(w, status, map[string]any{"error": err.Error(), "status": status})
}

func httpStatus(err error) int {
	switch {
	case errors.Is(err, model.ErrFrozen):
		return http.StatusLocked
	case errors.Is(err, model.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, model.ErrLeaseInvalid):
		return http.StatusConflict
	case errors.Is(err, model.ErrParamMismatch):
		return http.StatusConflict
	case errors.Is(err, model.ErrInvalidArgument):
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

func fmtInvalid(err error) error {
	return errors.Join(model.ErrInvalidArgument, err)
}
