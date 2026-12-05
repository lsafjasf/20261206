package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"abquality/internal/experiment"
)

func (s *Server) createExperiment(w http.ResponseWriter, r *http.Request) {
	var spec experiment.ExperimentSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	st, err := s.engine.Create(spec)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) listExperiments(w http.ResponseWriter, _ *http.Request) {
	ids, err := s.engine.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"experimentIds": ids})
}

func (s *Server) getExperiment(w http.ResponseWriter, r *http.Request) {
	st, err := s.engine.Get(r.PathValue("id"))
	if err != nil {
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) ingest(w http.ResponseWriter, r *http.Request) {
	var req experiment.IngestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.engine.Ingest(r.PathValue("id"), req)
	if err != nil {
		if errors.Is(err, experiment.ErrInvalidCall) {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if errors.Is(err, experiment.ErrExperimentStopped) {
			writeError(w, http.StatusConflict, err)
			return
		}
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) evaluate(w http.ResponseWriter, r *http.Request) {
	receipt, err := s.engine.Evaluate(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, experiment.ErrExperimentStopped) {
			writeError(w, http.StatusConflict, err)
			return
		}
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

type detailRequest struct {
	Detail string `json:"detail"`
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	var req detailRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	st, err := s.engine.Stop(r.PathValue("id"), req.Detail)
	if err != nil {
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	var req detailRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	st, err := s.engine.Rollback(r.PathValue("id"), req.Detail)
	if err != nil {
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) receipts(w http.ResponseWriter, r *http.Request) {
	items, err := s.engine.Receipts(r.PathValue("id"))
	if err != nil {
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": items})
}

func (s *Server) failures(w http.ResponseWriter, r *http.Request) {
	items, err := s.engine.Failures(r.PathValue("id"))
	if err != nil {
		s.mapLoadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"failures": items})
}

func (s *Server) mapLoadError(w http.ResponseWriter, err error) {
	if errors.Is(err, experiment.ErrExperimentStopped) {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeError(w, http.StatusNotFound, err)
}
