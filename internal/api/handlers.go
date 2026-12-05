package api

import (
	"net/http"

	"dedupcluster/internal/cluster"
	"dedupcluster/internal/model"
)

func (s *Server) handleListClusters(w http.ResponseWriter, r *http.Request) {
	clusters := s.svc.ListClusters()
	writeJSON(w, http.StatusOK, map[string]any{"clusters": clusters, "count": len(clusters)})
}

func (s *Server) handleGetCluster(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c, err := s.svc.GetCluster(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req cluster.DecisionRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.svc.Decide(id, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type reassignRequest struct {
	SampleID string `json:"sampleId"`
	Actor    string `json:"actor"`
}

func (s *Server) handleReassign(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req reassignRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.SampleID == "" {
		writeError(w, &badRequestError{msg: "sampleId is required"})
		return
	}
	c, err := s.svc.ReassignRepresentative(id, req.SampleID, req.Actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleMapping(w http.ResponseWriter, r *http.Request) {
	mappings := s.svc.Mapping()
	writeJSON(w, http.StatusOK, map[string]any{"mappings": mappings, "count": len(mappings)})
}

func (s *Server) handleEvalSet(w http.ResponseWriter, r *http.Request) {
	items := s.svc.EvalSet()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

type statsResponse struct {
	cluster.Stats
	RewritesTotal    int            `json:"rewritesTotal"`
	RewritesByStatus map[string]int `json:"rewritesByStatus"`
}

func (s *Server) rewriteStats() (int, map[string]int) {
	recs := s.mock.Records()
	byStatus := map[string]int{}
	for _, rec := range recs {
		byStatus[string(rec.Status)]++
	}
	return len(recs), byStatus
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st := s.svc.Stats()
	rwTotal, rwByStatus := s.rewriteStats()
	writeJSON(w, http.StatusOK, statsResponse{Stats: st, RewritesTotal: rwTotal, RewritesByStatus: rwByStatus})
}

// statusPayload is the data source for the /status dashboard.
type statusPayload struct {
	Stats      statsResponse         `json:"stats"`
	Clusters   []model.Cluster       `json:"clusters"`
	Mappings   []model.MappingEntry  `json:"mappings"`
	EvalSet    []cluster.EvalItem    `json:"evalSet"`
	Rewrites   []model.RewriteRecord `json:"rewrites"`
	Dimensions map[string]int        `json:"differenceDimensions"`
}

func (s *Server) handleStatusJSON(w http.ResponseWriter, r *http.Request) {
	st := s.svc.Stats()
	rwTotal, rwByStatus := s.rewriteStats()
	clusters := s.svc.ListClusters()
	mappings := s.svc.Mapping()
	evalSet := s.svc.EvalSet()
	rewrites := s.mock.Records()

	dims := map[string]int{}
	for _, c := range clusters {
		for _, d := range c.Differences {
			dims[d.Dimension]++
		}
	}

	writeJSON(w, http.StatusOK, statusPayload{
		Stats:      statsResponse{Stats: st, RewritesTotal: rwTotal, RewritesByStatus: rwByStatus},
		Clusters:   clusters,
		Mappings:   mappings,
		EvalSet:    evalSet,
		Rewrites:   rewrites,
		Dimensions: dims,
	})
}

func (s *Server) handleGetSample(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	smp, err := s.svc.GetSample(id)
	if err != nil {
		writeError(w, err)
		return
	}
	var mapping *model.MappingEntry
	for _, m := range s.svc.Mapping() {
		if m.SampleID == id {
			mm := m
			mapping = &mm
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sample": smp, "mapping": mapping})
}
