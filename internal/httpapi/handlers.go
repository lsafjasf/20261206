package httpapi

import (
	"encoding/json"
	"net/http"

	"datasentinel/internal/service"
)

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) ingestSample(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req service.IngestRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	sample, clusters, err := s.svc.Ingest(req)
	if err != nil {
		s.responder.fail(w, http.StatusUnprocessableEntity, role, "ingest_failed", err.Error())
		return
	}
	s.responder.write(w, http.StatusCreated, role, map[string]any{
		"sample": sample, "clusters": clusters,
	})
}

func (s *Server) listSamples(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	s.responder.write(w, http.StatusOK, role, map[string]any{
		"samples": s.svc.Store.ListSamples(),
	})
}

func (s *Server) getSample(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	sample, err := s.svc.Store.GetSample(r.PathValue("id"))
	if err != nil {
		s.responder.fail(w, http.StatusNotFound, role, "not_found", err.Error())
		return
	}
	s.responder.write(w, http.StatusOK, role, map[string]any{"sample": sample})
}

type replaceRequest struct {
	Content string `json:"content"`
	Actor   string `json:"actor"`
}

func (s *Server) replaceCopy(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req replaceRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	if req.Actor == "" {
		req.Actor = string(role)
	}
	sample, affected, err := s.svc.ReplaceOneCopy(r.PathValue("id"), req.Content, req.Actor)
	if err != nil {
		s.responder.fail(w, http.StatusNotFound, role, "not_found", err.Error())
		return
	}
	s.responder.write(w, http.StatusOK, role, map[string]any{
		"sample":  sample,
		"cluster": affected,
		"warning": "single-copy replacement does not clear cluster contamination",
	})
}

func (s *Server) listClusters(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	clusters := s.svc.Store.ListClusters()
	s.responder.write(w, http.StatusOK, role, map[string]any{"clusters": visibleClusters(role, clusters)})
}

func (s *Server) getCluster(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	c, ok := s.svc.Store.GetCluster(r.PathValue("id"))
	if !ok {
		s.responder.fail(w, http.StatusNotFound, role, "not_found", "cluster not found")
		return
	}
	s.responder.write(w, http.StatusOK, role, map[string]any{"cluster": visibleCluster(role, c)})
}

type withdrawRequest struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
}

func (s *Server) withdrawCluster(w http.ResponseWriter, r *http.Request) {
	role := roleFrom(r.Context())
	var req withdrawRequest
	if err := decode(r, &req); err != nil {
		s.responder.fail(w, http.StatusBadRequest, role, "bad_request", err.Error())
		return
	}
	if req.Actor == "" {
		req.Actor = string(role)
	}
	result, err := s.svc.WithdrawCluster(r.PathValue("id"), req.Actor, req.Reason)
	if err != nil {
		s.responder.fail(w, http.StatusNotFound, role, "not_found", err.Error())
		return
	}
	s.responder.write(w, http.StatusOK, role, map[string]any{"withdrawal": result})
}
