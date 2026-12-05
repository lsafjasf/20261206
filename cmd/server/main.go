package main

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"

	"reviewcal/internal/calibration"
)

type server struct {
	svc   *calibration.Service
	store *calibration.Store
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/models", s.handleModels)
	mux.HandleFunc("GET /api/thresholds", s.handleThresholds)
	mux.HandleFunc("POST /api/thresholds", s.handleThresholdChange)
	mux.HandleFunc("GET /api/calibration/report", s.handleReport)
	mux.HandleFunc("GET /api/judgments", s.handleJudgments)
	mux.HandleFunc("GET /api/samples", s.handleSamples)
	mux.HandleFunc("POST /api/mock/reseed", s.handleReseed)
	return mux
}

func (s *server) handleModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Models)
}

func (s *server) handleThresholds(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Thresholds())
}

func (s *server) handleThresholdChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version   string  `json:"version"`
		Threshold float64 `json:"threshold"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	change, err := s.svc.ChangeThreshold(req.Version, req.Threshold)
	if errors.Is(err, calibration.ErrObserveOnly) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":  err.Error(),
			"change": change,
		})
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, change)
}

func (s *server) handleReport(w http.ResponseWriter, r *http.Request) {
	oldV := r.URL.Query().Get("old")
	newV := r.URL.Query().Get("new")
	if oldV == "" || newV == "" {
		writeErr(w, http.StatusBadRequest, "query params old and new are required")
		return
	}
	report, err := s.svc.Report(oldV, newV)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *server) handleJudgments(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"judgments": s.svc.Judgments()})
}

func (s *server) handleSamples(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("disputed") == "true" {
		oldV := r.URL.Query().Get("old")
		newV := r.URL.Query().Get("new")
		report, err := s.svc.Report(oldV, newV)
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report.DisputedSamples)
		return
	}
	writeJSON(w, http.StatusOK, s.store.Reviews)
}

func (s *server) handleReseed(w http.ResponseWriter, _ *http.Request) {
	s.store.Reviews.Samples = calibration.GenerateMockSamples(calibration.DefaultMockConfig())
	if err := s.store.SaveAll(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"samples": len(s.store.Reviews.Samples)})
}

func main() {
	dataDir := flag.String("data", "data", "directory with JSON record files")
	addr := flag.String("addr", ":8080", "listen address")
	seed := flag.Bool("seed", true, "seed mock data when records are empty")
	flag.Parse()

	store, err := calibration.OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	if *seed {
		if err := calibration.SeedStore(store, calibration.DefaultMockConfig()); err != nil {
			log.Fatalf("seed store: %v", err)
		}
	}
	srv := &server{svc: calibration.NewService(store), store: store}
	log.Printf("listening on %s, data dir %s", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, srv.routes()))
}
