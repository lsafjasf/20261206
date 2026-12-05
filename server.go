package vswitch

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// NewServer exposes the engine and the mock provider over HTTP using
// only the standard library mux (Go 1.22+ method patterns).
func NewServer(e *Engine, m *MockProvider, s *Store) http.Handler {
	srv := &server{engine: e, mock: m, store: s}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /batches", srv.createBatch)
	mux.HandleFunc("GET /batches/{id}", srv.getBatch)
	mux.HandleFunc("POST /batches/{id}/run", srv.runBatch)
	mux.HandleFunc("POST /batches/{id}/switch", srv.switchVersion)
	mux.HandleFunc("POST /batches/{id}/rollback", srv.rollback)
	mux.HandleFunc("GET /batches/{id}/receipts", srv.receipts)
	mux.HandleFunc("GET /mock/stream", srv.mockStream)
	mux.HandleFunc("POST /compare", srv.compare)
	return mux
}

type server struct {
	engine *Engine
	mock   *MockProvider
	store  *Store
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *server) createBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Caller  string `json:"caller"`
		Version string `json:"version"`
		Steps   []Step `json:"steps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	b, err := s.engine.NewBatch(req.Caller, req.Version, req.Steps)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *server) getBatch(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.LoadBatch(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *server) runBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.URL.Query().Get("all") == "1" {
		recs, err := s.engine.RunAll(id)
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"receipts": recs})
		return
	}
	rec, err := s.engine.RunNext(id)
	if errors.Is(err, ErrNoPendingSteps) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "no pending steps"})
		return
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *server) switchVersion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	b, err := s.engine.SwitchVersion(r.PathValue("id"), req.Version, req.Reason)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *server) rollback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	b, err := s.engine.Rollback(r.PathValue("id"), req.Reason)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *server) receipts(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.LoadBatch(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": b.Receipts})
}

// mockStream serves one version's mock response as Server-Sent Events.
func (s *server) mockStream(w http.ResponseWriter, r *http.Request) {
	version := r.URL.Query().Get("version")
	prompt := r.URL.Query().Get("prompt")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	err := s.mock.Stream(r.Context(), version, prompt, func(line string) error {
		_, err := fmt.Fprintf(w, "data: %s\n\n", line)
		flusher.Flush()
		return err
	})
	if err != nil {
		fmt.Fprintf(w, "event: error\ndata: %q\n\n", err.Error())
	}
}

func (s *server) compare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Caller   string `json:"caller"`
		Prompt   string `json:"prompt"`
		VersionA string `json:"version_a"`
		VersionB string `json:"version_b"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	report, err := s.mock.Compare(r.Context(), req.Caller, req.Prompt, req.VersionA, req.VersionB)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveReport(report); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
