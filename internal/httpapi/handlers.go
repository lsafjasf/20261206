package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"factcheck/internal/engine"
	"factcheck/internal/store"
)

type Server struct {
	store  *store.Store
	engine *engine.Engine
	now    func() time.Time
}

func New(st *store.Store, eng *engine.Engine) *Server {
	return &Server{store: st, engine: eng, now: time.Now}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /claims", s.handleListClaims)
	mux.HandleFunc("GET /claims/{claimId}/check", s.handleCheck)
	mux.HandleFunc("GET /adjudications", s.handleListAdjudications)
	mux.HandleFunc("POST /adjudications", s.handleAddAdjudication)
	mux.HandleFunc("GET /model-candidates", s.handleListCandidates)
	mux.HandleFunc("POST /claims/{claimId}/sentences/{sentenceId}/model-answer", s.handleModelAnswer)
	return mux
}

type checkQuery struct {
	AsOf   time.Time
	Region string
}

type adjudicationRequest struct {
	ClaimID          string `json:"claimId"`
	SentenceID       string `json:"sentenceId"`
	Verdict          string `json:"verdict"`
	Rationale        string `json:"rationale"`
	Reviewer         string `json:"reviewer"`
	QueryRegion      string `json:"queryRegion"`
	RetainedConflict bool   `json:"retainedConflict"`
}

type candidateRequest struct {
	Model     string `json:"model"`
	QueryAsOf string `json:"queryAsOf"`
	Region    string `json:"region"`
}

type errorBody struct {
	Error string `json:"error"`
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListClaims(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Dataset().Claims)
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	claimID := r.PathValue("claimId")
	q, err := parseCheckQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	report, ok := s.engine.RecomputeClaim(claimID, engine.QueryContext{AsOf: q.AsOf, Region: q.Region})
	if !ok {
		writeError(w, http.StatusNotFound, "claim not found: "+claimID)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAddAdjudication(w http.ResponseWriter, r *http.Request) {
	var req adjudicationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	q, err := parseCheckQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	adj, err := s.store.AddAdjudication(store.Adjudication{
		ClaimID:          req.ClaimID,
		SentenceID:       req.SentenceID,
		Verdict:          req.Verdict,
		Rationale:        req.Rationale,
		Reviewer:         req.Reviewer,
		QueryAsOf:        q.AsOf,
		QueryRegion:      req.QueryRegion,
		RetainedConflict: req.RetainedConflict,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, adj)
}

func (s *Server) handleListAdjudications(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"adjudications": s.store.Adjudications()})
}

func (s *Server) handleListCandidates(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"candidates": s.store.Candidates()})
}

// handleModelAnswer recomputes the chain and emits a deterministic draft only.
// The response is never written as an adjudication.
func (s *Server) handleModelAnswer(w http.ResponseWriter, r *http.Request) {
	claimID := r.PathValue("claimId")
	sentenceID := r.PathValue("sentenceId")
	var req candidateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	asOf := s.now()
	if strings.TrimSpace(req.QueryAsOf) != "" {
		parsed, err := time.Parse(time.RFC3339, req.QueryAsOf)
		if err != nil {
			writeError(w, http.StatusBadRequest, "queryAsOf must be RFC3339")
			return
		}
		asOf = parsed
	}
	report, ok := s.engine.RecomputeClaim(claimID, engine.QueryContext{AsOf: asOf, Region: req.Region})
	if !ok {
		writeError(w, http.StatusNotFound, "claim not found: "+claimID)
		return
	}
	var sentence engine.SentenceReport
	found := false
	for _, sr := range report.Sentences {
		if sr.SentenceID == sentenceID {
			sentence = sr
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "sentence not found: "+sentenceID)
		return
	}
	suggested, rationale := buildCandidate(sentence)
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "local-deterministic-ranker"
	}
	cand, err := s.store.AddCandidate(store.ModelCandidate{
		ClaimID:    claimID,
		SentenceID: sentenceID,
		Model:      model,
		Suggested:  suggested,
		Rationale:  rationale,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"candidate":           cand,
		"conflict":            sentence.Conflict,
		"supporting":          sentence.Supporting,
		"refuting":            sentence.Refuting,
		"requiresHumanReview": true,
	})
}

func buildCandidate(sr engine.SentenceReport) (string, string) {
	c := sr.Conflict
	switch {
	case c.HasConflict:
		return "conflicted", "支持与反驳证据并存，模型不裁决；保留双方来源，提交人工复核。"
	case c.ApplicableRefuteCount > 0 && c.ApplicableSupportCount == 0:
		return "refute", "仅有适用的反驳证据，生成反驳候选，等待人工确认。"
	case c.ApplicableSupportCount > 0 && c.ApplicableRefuteCount == 0:
		return "support", "仅有适用的支持证据，生成支持候选，等待人工确认。"
	default:
		return "inconclusive", "没有适用证据（可能均已撤回或超出适用条件），无法形成候选结论。"
	}
}

func parseCheckQuery(r *http.Request) (checkQuery, error) {
	q := checkQuery{AsOf: time.Now().UTC()}
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return checkQuery{}, errors.New("asOf must be RFC3339")
		}
		q.AsOf = parsed
	}
	q.Region = strings.TrimSpace(r.URL.Query().Get("region"))
	return q, nil
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}
