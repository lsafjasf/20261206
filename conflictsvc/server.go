package main

import (
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	store *Store
	mux   *http.ServeMux
}

func NewServer(store *Store) *Server {
	s := &Server{store: store, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /proposals", s.handleProposal)
	s.mux.HandleFunc("GET /batches", s.handleBatches)
	s.mux.HandleFunc("GET /batches/{batch}", s.handleBatchPage)
	s.mux.HandleFunc("POST /decisions", s.handleDecision)
	s.mux.HandleFunc("POST /merge", s.handleMerge)
	s.mux.HandleFunc("POST /rollback/{mergeID}", s.handleRollback)
	s.mux.HandleFunc("GET /state", s.handleState)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) handleProposal(w http.ResponseWriter, r *http.Request) {
	var p Proposal
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "非法 JSON: " + err.Error()})
		return
	}
	if p.AgentID == "" || p.Tool == "" || p.Param == "" || p.PlannedVersion == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id/tool/param/planned_version 必填"})
		return
	}
	p.CreatedAt = time.Now()
	saved, err := s.store.AddProposal(p)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleBatches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"epoch":   s.store.Epoch(),
		"batches": s.store.Batches(),
	})
}

func (s *Server) conflictsForBatch(batch string) []ConflictSet {
	var props []Proposal
	s.store.mu.Lock()
	for _, p := range s.store.proposals {
		if p.PlannedVersion == batch {
			props = append(props, p)
		}
	}
	s.store.mu.Unlock()
	return ConflictSets(props, s.store.DecisionFor)
}

func (s *Server) handleBatchPage(w http.ResponseWriter, r *http.Request) {
	batch := r.PathValue("batch")
	if r.Header.Get("Accept") == "application/json" {
		writeJSON(w, http.StatusOK, s.conflictsForBatch(batch))
		return
	}
	data := struct {
		Batch     string
		Epoch     int
		Conflicts []ConflictSet
	}{batch, s.store.Epoch(), s.conflictsForBatch(batch)}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	batchPageTpl.Execute(w, data)
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key       ConflictKey `json:"key"`
		Chosen    string      `json:"chosen"`
		Rationale string      `json:"rationale"`
		DecidedBy string      `json:"decided_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "非法 JSON: " + err.Error()})
		return
	}
	if strings.TrimSpace(req.Rationale) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "必须填写选择理由 rationale"})
		return
	}
	if req.DecidedBy == "" {
		req.DecidedBy = "human"
	}
	// 安全限制优先：即使多数代理投票该取值，也不允许自动或人工绕过。
	if violation, ok := CheckSafety(req.Key.Permission, req.Key.Tool, req.Key.Param, req.Chosen); !ok {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":     "安全限制拒绝该取值，多数票不能覆盖安全限制",
			"violation": violation,
		})
		return
	}
	props := s.store.Proposals(req.Key)
	found := false
	for _, p := range props {
		if !p.Stale && p.Value == req.Chosen {
			found = true
			break
		}
	}
	if !found {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "所选值不在该冲突集的有效候选中"})
		return
	}
	d := Decision{
		Key:       req.Key,
		Chosen:    req.Chosen,
		Rationale: req.Rationale,
		DecidedBy: req.DecidedBy,
		DecidedAt: time.Now(),
	}
	ev := Evidence{Key: req.Key, Proposals: props, CapturedAt: time.Now()}
	saved, err := s.store.AddDecision(d, ev)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Batch       string   `json:"batch"`
		DecisionIDs []string `json:"decision_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "非法 JSON: " + err.Error()})
		return
	}
	m, err := s.store.Merge(req.Batch, req.DecisionIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Rollback(r.PathValue("mergeID")); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rolled back"})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"epoch":     s.store.epoch,
		"proposals": s.store.proposals,
		"decisions": s.store.decisions,
		"merges":    s.store.merges,
	})
}

var batchPageTpl = template.Must(template.New("batch").Parse(batchPageHTML))
