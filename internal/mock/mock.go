// Package mock is a local tool server used to reproduce duplicate,
// out-of-order and delayed responses for batch-call verification.
package mock

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Record is one observed invocation, kept for reconciliation and audits.
type Record struct {
	Seq      int       `json:"seq"`
	Key      string    `json:"key"`
	Tool     string    `json:"tool"`
	CallerID string    `json:"caller_id"`
	RunID    string    `json:"run_id"`
	At       time.Time `json:"at"`
}

// Server behaves per idempotency-key prefix:
//
//	ok-*      immediate 200 success
//	reject-*  422 rejection with a raw error body
//	slow-*    sleeps SlowDelay (past typical client timeouts) then succeeds
//	dup-*     processes the call twice (duplicate side effect) then succeeds
//	flake-*   first attempt per key fails transiently (503), later attempts succeed
type Server struct {
	SlowDelay time.Duration

	mu      sync.Mutex
	seq     int
	records []Record
	seen    map[string]int
	mux     *http.ServeMux
}

func New() *Server {
	s := &Server{SlowDelay: 300 * time.Millisecond, seen: map[string]int{}}
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("POST /invoke", s.handleInvoke)
	s.mux.HandleFunc("GET /records", s.handleRecords)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

type invokeReq struct {
	Key  string          `json:"key"`
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
}

func (s *Server) handleInvoke(w http.ResponseWriter, r *http.Request) {
	var req invokeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key == "" {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	callerID := r.Header.Get("X-Caller-Id")
	runID := r.Header.Get("X-Run-Id")

	s.record(req, callerID, runID)

	switch {
	case strings.HasPrefix(req.Key, "reject-"):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprintf(w, `{"error":"tool refused call","key":%q,"reason":"policy_denied"}`, req.Key)
	case strings.HasPrefix(req.Key, "slow-"):
		time.Sleep(s.SlowDelay)
		s.writeOK(w, req, callerID, runID)
	case strings.HasPrefix(req.Key, "dup-"):
		// Duplicate side effect: the same idempotency key is processed twice.
		s.record(req, callerID, runID)
		s.writeOK(w, req, callerID, runID)
	case strings.HasPrefix(req.Key, "flake-"):
		s.mu.Lock()
		n := s.seen[req.Key]
		s.seen[req.Key] = n + 1
		s.mu.Unlock()
		if n == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, `{"error":"transient upstream failure","key":%q}`, req.Key)
			return
		}
		s.writeOK(w, req, callerID, runID)
	default: // ok-* and anything else
		s.writeOK(w, req, callerID, runID)
	}
}

func (s *Server) record(req invokeReq, callerID, runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	s.records = append(s.records, Record{
		Seq: s.seq, Key: req.Key, Tool: req.Tool,
		CallerID: callerID, RunID: runID, At: time.Now().UTC(),
	})
}

func (s *Server) writeOK(w http.ResponseWriter, req invokeReq, callerID, runID string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"ok":true,"key":%q,"tool":%q,"caller_id":%q,"run_id":%q}`,
		req.Key, req.Tool, callerID, runID)
}

// handleRecords returns invocation records, optionally filtered by ?key=.
// Records are returned in arrival order, which may be out-of-order relative
// to the caller's submission order due to per-key delays.
func (s *Server) handleRecords(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	s.mu.Lock()
	out := make([]Record, 0, len(s.records))
	for _, rec := range s.records {
		if key == "" || rec.Key == key {
			out = append(out, rec)
		}
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"records": out})
}

// Records is a local accessor used by in-process tests.
func (s *Server) Records(key string) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Record
	for _, rec := range s.records {
		if key == "" || rec.Key == key {
			out = append(out, rec)
		}
	}
	return out
}
