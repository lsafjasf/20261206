package api

import (
	"net/http"
)

func (s *Server) handleSnapshots(w http.ResponseWriter, r *http.Request) {
	taskID := r.URL.Query().Get("taskId")
	items, err := s.guard.Store().ListSnapshots(taskID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleOverruns(w http.ResponseWriter, r *http.Request) {
	taskID := r.URL.Query().Get("taskId")
	items, err := s.guard.Store().ListOverruns(taskID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	taskID := r.URL.Query().Get("taskId")
	items, err := s.guard.Store().ListApprovals(taskID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleMockTools(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"tools": s.mock.Catalog(),
		"count": len(s.mock.Catalog()),
	})
}

func (s *Server) handleMockExecutions(w http.ResponseWriter, r *http.Request) {
	execs := s.mock.Executions()
	writeJSON(w, http.StatusOK, map[string]any{"executions": execs, "count": len(execs)})
}
