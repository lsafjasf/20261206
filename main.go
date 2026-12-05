package main

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"strings"
)

type server struct {
	st          *store
	mock        mockModel
	snapshotDir string
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dir := flag.String("snapshot-dir", "snapshots", "directory for JSON snapshots")
	flag.Parse()

	srv := &server{st: newStore(), snapshotDir: *dir}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/samples", srv.handleAddSample)
	mux.HandleFunc("POST /v1/query", srv.handleQuery)
	mux.HandleFunc("GET /v1/calibration", srv.handleCalibration)
	mux.HandleFunc("POST /v1/thresholds", srv.handleSetThreshold)
	mux.HandleFunc("GET /v1/decisions", srv.handleDecisions)
	mux.HandleFunc("GET /v1/review", srv.handleReview)
	mux.HandleFunc("POST /v1/snapshot", srv.handleSnapshot)
	mux.HandleFunc("GET /v1/mock", srv.handleMock)

	log.Printf("calibration service listening on %s (snapshots: %s)", *addr, *dir)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

// handleAddSample ingests one feedback sample and reports any anomalies
// routed to the human review queue.
func (s *server) handleAddSample(w http.ResponseWriter, r *http.Request) {
	var sm Sample
	if err := json.NewDecoder(r.Body).Decode(&sm); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if sm.Task == "" || sm.Version == "" {
		writeErr(w, http.StatusBadRequest, errors.New("task and version are required"))
		return
	}
	if sm.Confidence < 0 || sm.Confidence > 1 {
		writeErr(w, http.StatusBadRequest, errors.New("confidence must be in [0,1]"))
		return
	}
	anomalies := s.st.addSample(sm)
	writeJSON(w, http.StatusCreated, map[string]any{"anomalies": anomalies})
}

// handleQuery evaluates a query result. When no confidence is supplied,
// the local mock produces one.
func (s *server) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req QueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Task == "" || req.Version == "" || req.Query == "" {
		writeErr(w, http.StatusBadRequest, errors.New("task, version and query are required"))
		return
	}
	answer := req.Answer
	confidence := 0.0
	if req.Confidence != nil {
		if *req.Confidence < 0 || *req.Confidence > 1 {
			writeErr(w, http.StatusBadRequest, errors.New("confidence must be in [0,1]"))
			return
		}
		confidence = *req.Confidence
	} else {
		answer, confidence = s.mock.answer(req.Task, req.Version, req.Query)
	}
	d := s.st.evaluate(req, answer, confidence)
	writeJSON(w, http.StatusOK, d)
}

func (s *server) handleCalibration(w http.ResponseWriter, r *http.Request) {
	task, version := r.URL.Query().Get("task"), r.URL.Query().Get("version")
	if task == "" || version == "" {
		writeErr(w, http.StatusBadRequest, errors.New("task and version query params are required"))
		return
	}
	s.st.mu.Lock()
	cal := buildCalibration(task, version, s.st.samples)
	s.st.mu.Unlock()
	writeJSON(w, http.StatusOK, cal)
}

// handleSetThreshold creates a new immutable threshold snapshot. Past
// decisions keep their original snapshot reference.
func (s *server) handleSetThreshold(w http.ResponseWriter, r *http.Request) {
	var ts ThresholdSnapshot
	if err := json.NewDecoder(r.Body).Decode(&ts); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if ts.Task == "" || ts.Version == "" {
		writeErr(w, http.StatusBadRequest, errors.New("task and version are required"))
		return
	}
	if ts.PassThreshold <= 0 || ts.PassThreshold >= 1 {
		writeErr(w, http.StatusBadRequest, errors.New("pass_threshold must be in (0,1)"))
		return
	}
	if ts.MinSamples < 1 {
		writeErr(w, http.StatusBadRequest, errors.New("min_samples must be >= 1"))
		return
	}
	if ts.InsufficientMode != DecisionRefuse && ts.InsufficientMode != DecisionEscalate {
		writeErr(w, http.StatusBadRequest, errors.New("insufficient_mode must be refuse or escalate"))
		return
	}
	writeJSON(w, http.StatusCreated, s.st.setThreshold(ts))
}

func (s *server) handleDecisions(w http.ResponseWriter, r *http.Request) {
	task, version := r.URL.Query().Get("task"), r.URL.Query().Get("version")
	s.st.mu.Lock()
	out := make([]Decision, 0, len(s.st.decisions))
	for _, d := range s.st.decisions {
		if (task == "" || d.Task == task) && (version == "" || d.Version == version) {
			out = append(out, d)
		}
	}
	s.st.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (s *server) handleReview(w http.ResponseWriter, r *http.Request) {
	openOnly := !strings.EqualFold(r.URL.Query().Get("all"), "true")
	s.st.mu.Lock()
	out := make([]ReviewItem, 0, len(s.st.review))
	for _, item := range s.st.review {
		if openOnly && !item.Open {
			continue
		}
		out = append(out, item)
	}
	s.st.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// handleSnapshot validates sample counts and the threshold snapshot, then
// writes the JSON snapshot file.
func (s *server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task    string `json:"task"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	path, snap, err := s.st.writeSnapshot(s.snapshotDir, req.Task, req.Version)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errInsufficientSamples) {
			status = http.StatusConflict
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"path": path, "snapshot": snap})
}

// handleMock exposes the local mock's varied confidence outputs.
func (s *server) handleMock(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	task, version, query := q.Get("task"), q.Get("version"), q.Get("query")
	if task == "" || version == "" || query == "" {
		writeErr(w, http.StatusBadRequest, errors.New("task, version and query params are required"))
		return
	}
	answer, confidence := s.mock.answer(task, version, query)
	writeJSON(w, http.StatusOK, map[string]any{"answer": answer, "confidence": confidence})
}
