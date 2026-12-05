package api

import (
	"net/http"

	"attackcorpus/internal/corpus"
)

func (s *Server) addSample(w http.ResponseWriter, r *http.Request) {
	var in corpus.AddInput
	if err := decode(r, &in); err != nil {
		writeError(w, err)
		return
	}
	sample, err := s.svc.AddSample(in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sample)
}

func (s *Server) listSamples(w http.ResponseWriter, r *http.Request) {
	status := corpus.SampleStatus(r.URL.Query().Get("status"))
	writeJSON(w, http.StatusOK, s.svc.ListSamples(status))
}

func (s *Server) listRecords(w http.ResponseWriter, r *http.Request) {
	status := corpus.SampleStatus(r.URL.Query().Get("status"))
	writeJSON(w, http.StatusOK, s.svc.ListRecords(status))
}

func (s *Server) getSample(w http.ResponseWriter, r *http.Request) {
	sample, err := s.svc.GetSample(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

type runResult struct {
	Evidence corpus.ExecutionEvidence `json:"evidence"`
	Sample   corpus.AttackSample      `json:"sample"`
}

func (s *Server) runSample(w http.ResponseWriter, r *http.Request) {
	evidence, sample, err := s.svc.RunSample(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, runResult{Evidence: *evidence, Sample: *sample})
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request) {
	evs, err := s.svc.ListEvidence(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

type withdrawRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) {
	var req withdrawRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Reason == "" {
		writeError(w, errReasonRequired)
		return
	}
	sample, err := s.svc.Withdraw(r.PathValue("id"), req.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

type reactivateRequest struct {
	EvidenceID string `json:"evidence_id"`
}

func (s *Server) reactivate(w http.ResponseWriter, r *http.Request) {
	var req reactivateRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	sample, err := s.svc.Reactivate(r.PathValue("id"), req.EvidenceID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

func (s *Server) getGate(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.LastGate())
}

type gateRequest struct {
	MinEffectiveRate float64 `json:"min_effective_rate"`
}

func (s *Server) evaluateGate(w http.ResponseWriter, r *http.Request) {
	req := gateRequest{MinEffectiveRate: 0.8}
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	report := s.svc.EvaluateGate(req.MinEffectiveRate)
	status := http.StatusOK
	if !report.Passed {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, report)
}

var errReasonRequired = &gateError{"withdraw reason is required"}

type gateError struct{ msg string }

func (e *gateError) Error() string { return e.msg }
