package handoff

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

//go:embed static/index.html
var handoffPage []byte

type server struct {
	service *Service
}

type handoffList struct {
	Items     []Handoff `json:"items"`
	Count     int       `json:"count"`
	Interface string    `json:"interface"`
}

type checkpointRequest struct {
	TaskID    string          `json:"task_id"`
	Version   uint64          `json:"version"`
	Candidate json.RawMessage `json:"candidate"`
	Plan      json.RawMessage `json:"plan"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func NewHandler(service *Service) http.Handler {
	s := &server{service: service}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/handoffs", s.listHandoffs)
	mux.HandleFunc("POST /api/v1/handoffs", s.submitHandoff)
	mux.HandleFunc("GET /api/v1/checkpoints/{taskID}", s.getCheckpoint)
	mux.HandleFunc("POST /api/v1/checkpoints", s.createCheckpoint)
	mux.HandleFunc("GET /api/v1/mock/samples", s.listMockSamples)
	mux.HandleFunc("GET /api/v1/mock/samples/{sampleID}", s.getMockSample)
	mux.HandleFunc("POST /api/v1/mock/samples/{sampleID}/run", s.runMockSample)
	return mux
}

func (s *server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(handoffPage)
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) listHandoffs(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = parsed
	}
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	items := s.service.Handoffs(taskID, limit)
	writeJSON(w, http.StatusOK, handoffList{
		Items:     items,
		Count:     len(items),
		Interface: "/api/v1/handoffs",
	})
}

func (s *server) submitHandoff(w http.ResponseWriter, r *http.Request) {
	var sub Submission
	if err := decodeBody(w, r, &sub); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.service.Submit(sub)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) getCheckpoint(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.PathValue("taskID"))
	cp, err := s.service.Checkpoint(taskID)
	if err != nil {
		if errors.Is(err, ErrCheckpointNotFound) {
			writeError(w, http.StatusNotFound, "checkpoint not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *server) createCheckpoint(w http.ResponseWriter, r *http.Request) {
	var req checkpointRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cp, err := s.service.CreateCheckpoint(req.TaskID, req.Version, req.Candidate, req.Plan)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cp)
}

func (s *server) listMockSamples(w http.ResponseWriter, r *http.Request) {
	samples, err := LoadMockSamples()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     samples,
		"count":     len(samples),
		"interface": "/api/v1/mock/samples",
	})
}

func (s *server) getMockSample(w http.ResponseWriter, r *http.Request) {
	sample, err := FindMockSample(strings.TrimSpace(r.PathValue("sampleID")))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

func (s *server) runMockSample(w http.ResponseWriter, r *http.Request) {
	sampleID := strings.TrimSpace(r.PathValue("sampleID"))
	result, err := s.service.RunMockSample(sampleID)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	reader := http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is required")
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
