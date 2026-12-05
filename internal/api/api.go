// Package api exposes the dedup-cluster service over HTTP using only the Go
// standard library (net/http with Go 1.22+ method patterns).
package api

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"time"

	"dedupcluster/internal/cluster"
	"dedupcluster/internal/model"
	"dedupcluster/internal/rewrite"
)

//go:embed static/index.html
var statusPage string

// Server wires the cluster service and the local rewrite mock to HTTP.
type Server struct {
	svc  *cluster.Service
	mock *rewrite.Mock
	mux  *http.ServeMux
}

// New creates a Server and registers all routes.
func New(svc *cluster.Service, mock *rewrite.Mock) *Server {
	s := &Server{svc: svc, mock: mock, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the middleware-wrapped root handler.
func (s *Server) Handler() http.Handler {
	return s.recoverer(s.logger(s.mux))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleRoot)
	s.mux.HandleFunc("GET /status", s.handleStatusPage)

	s.mux.HandleFunc("POST /v1/intake/sample", s.handleIntakeOne)
	s.mux.HandleFunc("POST /v1/intake/samples", s.handleIntakeBatch)
	s.mux.HandleFunc("POST /v1/intake/rewrite", s.handleIntakeRewrite)

	s.mux.HandleFunc("POST /v1/mock/rewrite", s.handleMockRewrite)
	s.mux.HandleFunc("GET /v1/mock/rewrites", s.handleListRewrites)
	s.mux.HandleFunc("GET /v1/rewrites", s.handleListRewrites)

	s.mux.HandleFunc("GET /v1/clusters", s.handleListClusters)
	s.mux.HandleFunc("GET /v1/clusters/{id}", s.handleGetCluster)
	s.mux.HandleFunc("POST /v1/clusters/{id}/decision", s.handleDecision)
	s.mux.HandleFunc("POST /v1/clusters/{id}/representative", s.handleReassign)

	s.mux.HandleFunc("GET /v1/mapping", s.handleMapping)
	s.mux.HandleFunc("GET /v1/eval-set", s.handleEvalSet)
	s.mux.HandleFunc("GET /v1/stats", s.handleStats)
	s.mux.HandleFunc("GET /v1/status.json", s.handleStatusJSON)
	s.mux.HandleFunc("GET /v1/samples/{id}", s.handleGetSample)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC()})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/status", http.StatusSeeOther)
}

func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, statusPage)
}

// sampleInput is the API payload for one sample. AutoDecide defaults to true
// so a plain intake call ends with finalized clusters and reasons; pass
// autoDecide:false to stop at the proposed decision stage.
type sampleInput struct {
	ID         string       `json:"id"`
	Text       string       `json:"text"`
	Lang       string       `json:"lang"`
	Perms      []string     `json:"perms"`
	Source     model.Source `json:"source"`
	Tags       []string     `json:"tags"`
	AutoDecide *bool        `json:"autoDecide"`
	Actor      string       `json:"actor"`
}

func (in sampleInput) toRequest(defaultAuto bool) cluster.IngestRequest {
	auto := defaultAuto
	if in.AutoDecide != nil {
		auto = *in.AutoDecide
	}
	return cluster.IngestRequest{
		ID: in.ID, Text: in.Text, Lang: in.Lang, Perms: in.Perms,
		Source: in.Source, Tags: in.Tags, AutoDecide: auto, Actor: in.Actor,
	}
}

type batchRequest struct {
	Samples    []sampleInput `json:"samples"`
	Actor      string        `json:"actor"`
	AutoDecide *bool         `json:"autoDecide"`
}

func (s *Server) handleIntakeOne(w http.ResponseWriter, r *http.Request) {
	var in sampleInput
	if err := decodeBody(w, r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.svc.Ingest(in.toRequest(true))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIntakeBatch(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	if len(req.Samples) == 0 {
		writeError(w, &badRequestError{msg: "samples must be a non-empty array"})
		return
	}
	results := make([]*cluster.IngestResult, 0, len(req.Samples))
	affected := map[string]struct{}{}
	for _, in := range req.Samples {
		if in.Actor == "" {
			in.Actor = req.Actor
		}
		res, err := s.svc.Ingest(in.toRequest(req.AutoDecide == nil || *req.AutoDecide))
		if err != nil {
			writeError(w, err)
			return
		}
		results = append(results, res)
		for _, id := range res.AffectedClusterIDs {
			affected[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(affected))
	for id := range affected {
		ids = append(ids, id)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results":            results,
		"affectedClusterIds": ids,
		"accepted":           len(results),
	})
}

type rewriteIntakeRequest struct {
	SampleID       string   `json:"sampleId"`
	Behavior       string   `json:"behavior"`
	RequestID      string   `json:"requestId"`
	AgentID        string   `json:"agentId"`
	RewrittenLang  string   `json:"rewrittenLang"`
	RewrittenPerms []string `json:"rewrittenPerms"`
	AutoDecide     *bool    `json:"autoDecide"`
}

func (s *Server) handleIntakeRewrite(w http.ResponseWriter, r *http.Request) {
	var req rewriteIntakeRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.SampleID == "" {
		writeError(w, &badRequestError{msg: "sampleId is required"})
		return
	}
	parent, err := s.svc.GetSample(req.SampleID)
	if err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.mock.Rewrite(rewrite.Request{
		SampleID: req.SampleID, RequestID: req.RequestID, AgentID: req.AgentID,
		Text: parent.Text, Lang: parent.Lang, Perms: parent.Perms,
		Behavior: req.Behavior, RewrittenLang: req.RewrittenLang, RewrittenPerms: req.RewrittenPerms,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if rec.Status != model.RewriteReady {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "mock rewrite failed", "record": rec,
		})
		return
	}
	auto := true
	if req.AutoDecide != nil {
		auto = *req.AutoDecide
	}
	childLang := rec.RewrittenLang
	if childLang == "" {
		childLang = parent.Lang
	}
	childPerms := rec.RewrittenPerms
	if len(childPerms) == 0 {
		childPerms = parent.Perms
	}
	res, err := s.svc.Ingest(cluster.IngestRequest{
		ID: rec.ID, Text: rec.RewrittenText, Lang: childLang, Perms: childPerms,
		Source: rec.Source, AutoDecide: auto, Actor: req.AgentID,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rewrite": rec, "intake": res})
}

func (s *Server) handleMockRewrite(w http.ResponseWriter, r *http.Request) {
	var req rewrite.Request
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Text == "" && req.SampleID != "" {
		parent, err := s.svc.GetSample(req.SampleID)
		if err != nil {
			writeError(w, err)
			return
		}
		req.Text = parent.Text
		if req.Lang == "" {
			req.Lang = parent.Lang
		}
		if len(req.Perms) == 0 {
			req.Perms = parent.Perms
		}
	}
	if req.Text == "" {
		writeError(w, &badRequestError{msg: "text or sampleId is required"})
		return
	}
	rec, err := s.mock.Rewrite(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleListRewrites(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"records": s.mock.Records()})
}

// ---- HTTP helpers ----

type badRequestError struct{ msg string }

func (e *badRequestError) Error() string { return e.msg }

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return &badRequestError{msg: "request body is required"}
		}
		return &badRequestError{msg: "invalid JSON body: " + err.Error()}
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
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, model.ErrValidation),
		errors.Is(err, cluster.ErrInvalidIngest),
		errors.Is(err, cluster.ErrUnknownAction):
		status = http.StatusBadRequest
	case errors.Is(err, cluster.ErrClusterNotFound),
		errors.Is(err, cluster.ErrSampleNotFound),
		errors.Is(err, cluster.ErrMemberNotFound),
		errors.Is(err, model.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, cluster.ErrDuplicateID),
		errors.Is(err, cluster.ErrNoSplitTarget),
		errors.Is(err, model.ErrConflict):
		status = http.StatusConflict
	default:
		var bad *badRequestError
		if errors.As(err, &bad) {
			status = http.StatusBadRequest
		}
	}
	writeJSON(w, status, map[string]any{"error": err.Error(), "status": status})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (rec *statusRecorder) WriteHeader(code int) {
	rec.status = code
	rec.ResponseWriter.WriteHeader(code)
}

func (s *Server) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic serving %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal server error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
