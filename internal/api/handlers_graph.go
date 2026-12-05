package api

import (
	"net/http"
	"strconv"
)

func (s *Server) handleBlocks(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, "blocks", s.Engine.Blocks())
}

func (s *Server) handleResolutions(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, "resolutions", s.Engine.Resolutions())
}

// handleDeadlocks returns the full wait-graph analysis: cycles, interruptible
// nodes with score rationale, and candidate reorderings.
func (s *Server) handleDeadlocks(w http.ResponseWriter, r *http.Request) {
	report := s.Engine.Analyze()
	status := http.StatusOK
	if report.Deadlocked {
		status = http.StatusConflict
	}
	s.writeJSON(w, status, "wait_graph", report)
}

func (s *Server) handleTimeouts(w http.ResponseWriter, r *http.Request) {
	resolutions, err := s.Engine.ProcessTimeouts()
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "resolutions", resolutions)
}

func (s *Server) handleExpirations(w http.ResponseWriter, r *http.Request) {
	resolutions, err := s.Engine.ExpireLeases()
	if err != nil {
		s.mapError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, "resolutions", resolutions)
}

func parseInt(raw string) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	return v, nil
}
