package httpapi

import (
	"net/http"

	"regionpolicy/internal/domain"
	"regionpolicy/internal/engine"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": serviceName,
		"status":  "ok",
		"time":    s.now().UTC().Format(domain.TimestampLayout),
		"version": apiVersion,
	})
}

func (s *Server) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"policies": s.service.ListPolicies()})
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	policyID := r.PathValue("policyId")
	policy, err := s.service.GetPolicy(policyID)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (s *Server) handleScopes(w http.ResponseWriter, r *http.Request) {
	policyID := r.PathValue("policyId")
	date := queryDate(r)
	if date == "" {
		date = s.now().Format(domain.DateLayout)
	}
	region := r.URL.Query().Get("region")
	scopes, err := s.service.Scopes(policyID, date, region)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policyId": policyID,
		"date":     date,
		"scopes":   scopes,
	})
}

func (s *Server) handleRetrieve(w http.ResponseWriter, r *http.Request) {
	var request engine.QueryRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	snapshot, err := s.service.Query(request)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	var request engine.QueryRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	snapshot, err := s.service.Compare(request)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handleAddVersion(w http.ResponseWriter, r *http.Request) {
	policyID := r.PathValue("policyId")
	var version domain.Version
	if !decodeJSON(w, r, &version) {
		return
	}
	result, err := s.service.AddVersion(policyID, version)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	snapshots, err := s.service.ListSnapshots()
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snapshots})
}

func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.service.GetSnapshot(r.PathValue("snapshotId"))
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handleListConflicts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": s.service.ListConflicts()})
}

func (s *Server) handleGetConflict(w http.ResponseWriter, r *http.Request) {
	conflict, err := s.service.GetConflict(r.PathValue("conflictId"))
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, conflict)
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	var request engine.ResolveConflictRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	conflict, err := s.service.ResolveConflict(r.PathValue("conflictId"), request.Resolution)
	if err != nil {
		writeError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, conflict)
}
