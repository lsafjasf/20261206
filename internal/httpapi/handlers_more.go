package httpapi

import (
	"net/http"

	"datasentinel/internal/auth"
	"datasentinel/internal/domain"
	"datasentinel/internal/service"
)

// visibleCluster strips the evidence tree / leak path when the role lacks
// the matching permission, mirroring the export-time filtering.
func visibleCluster(role auth.Role, c domain.Cluster) map[string]any {
	entry := map[string]any{
		"id": c.ID, "sample_ids": c.SampleIDs,
		"contaminated": c.Contaminated, "version": c.Version, "updated_at": c.UpdatedAt,
	}
	if auth.Can(role, auth.PermEvidenceRead) {
		entry["evidence_tree"] = c.Tree
	}
	if auth.Can(role, auth.PermLeakRead) && c.LeakPath != nil {
		entry["leak_path"] = c.LeakPath
	}
	return entry
}

func visibleClusters(role auth.Role, clusters []domain.Cluster) []map[string]any {
	out := make([]map[string]any, 0, len(clusters))
	for _, c := range clusters {
		out = append(out, visibleCluster(role, c))
	}
	return out
}

func (s *Server) generateMockCopy(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req service.MockCopyRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	job, sample, clusters, err := s.svc.GenerateMockCopy(req)
	if err != nil {
		s.responder.fail(w, http.StatusUnprocessableEntity, role, "mock_failed", err.Error())
		return
	}
	s.responder.write(w, http.StatusCreated, role, map[string]any{
		"job": job, "sample": sample, "clusters": clusters,
	})
}

func (s *Server) listMockJobs(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{"jobs": s.svc.Mock.Jobs()})
}

func (s *Server) listBenchmarks(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{
		"benchmarks": s.svc.Store.ListBenchmarks(),
	})
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{
		"notifications": s.svc.Store.ListNotifications(),
	})
}

type modelRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) listModels(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{
		"versions": s.svc.Registry.List(), "active": s.svc.Registry.Active(),
	})
}

func (s *Server) releaseModel(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req modelRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	v, err := s.svc.Registry.Release(req.Name, req.Description)
	if err != nil {
		s.responder.fail(w, http.StatusUnprocessableEntity, role, "release_failed", err.Error())
		return
	}
	s.responder.write(w, http.StatusCreated, role, map[string]any{"model": v})
}

func (s *Server) rollbackModel(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req modelRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	if err := s.svc.Registry.Rollback(req.Name); err != nil {
		s.responder.fail(w, http.StatusNotFound, role, "rollback_failed", err.Error())
		return
	}
	s.responder.write(w, http.StatusOK, role, map[string]any{"active": s.svc.Registry.Active()})
}

func (s *Server) createExport(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	path, payload, err := s.svc.Export(role)
	if err != nil {
		s.responder.fail(w, http.StatusInternalServerError, role, "export_failed", err.Error())
		return
	}
	s.responder.write(w, http.StatusCreated, role, map[string]any{
		"file": path, "payload": payload,
	})
}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{"audit": s.svc.Store.AuditLog()})
}
