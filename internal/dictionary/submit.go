package dictionary

import (
	"fmt"
	"time"

	"termsvc/internal/domain"
)

// SubmitRequest is a proposed term mapping.
type SubmitRequest struct {
	LanguagePair  string             `json:"languagePair"`
	Domain        string             `json:"domain"`
	Source        string             `json:"source"`
	Synonyms      []string           `json:"synonyms,omitempty"`
	Abbreviations []string           `json:"abbreviations,omitempty"`
	Candidates    []domain.Candidate `json:"candidates"`
	Confidence    float64            `json:"confidence"`
	Actor         string             `json:"actor"`
	Note          string             `json:"note,omitempty"`
}

// SubmitResult reports where a submission landed.
type SubmitResult struct {
	Term        *domain.Term `json:"term"`
	Quarantined bool         `json:"quarantined"`
	Reason      string       `json:"reason,omitempty"`
}

// Submit adds a candidate mapping. Low-confidence submissions are
// quarantined and never merged into the active mapping directly.
func (s *Service) Submit(req SubmitRequest) (*SubmitResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.LoadMapping(req.LanguagePair, req.Domain)
	if err != nil {
		return nil, fmt.Errorf("%w: %s/%s", ErrMappingNotFound, req.LanguagePair, req.Domain)
	}
	if len(req.Candidates) == 0 {
		return nil, ErrNoCandidates
	}

	term := domain.Term{
		ID:            newTermID(state),
		Source:        req.Source,
		Synonyms:      req.Synonyms,
		Abbreviations: req.Abbreviations,
		Candidates:    req.Candidates,
		Confidence:    req.Confidence,
		Version:       state.Version,
		UpdatedAt:     time.Now().UTC(),
	}

	result := &SubmitResult{}
	if req.Confidence < ConfidenceThreshold {
		term.Status = domain.StatusQuarantined
		state.Quarantined = append(state.Quarantined, term)
		result.Quarantined = true
		result.Reason = fmt.Sprintf(
			"confidence %.2f below threshold %.2f; requires approval before merge",
			req.Confidence, ConfidenceThreshold)
		if err := s.appendAudit(domain.AuditEntry{
			Actor:        req.Actor,
			Action:       "submit-quarantine",
			LanguagePair: req.LanguagePair,
			Domain:       req.Domain,
			TermID:       term.ID,
			Note:         req.Note,
		}); err != nil {
			return nil, err
		}
	} else {
		term.Status = domain.StatusPending
		state.Terms = append(state.Terms, term)
		result.Reason = "queued for approval; not yet locked"
		if err := s.appendAudit(domain.AuditEntry{
			Actor:        req.Actor,
			Action:       "submit",
			LanguagePair: req.LanguagePair,
			Domain:       req.Domain,
			TermID:       term.ID,
			Note:         req.Note,
		}); err != nil {
			return nil, err
		}
	}
	state.UpdatedAt = time.Now().UTC()
	if err := s.store.SaveMapping(state); err != nil {
		return nil, err
	}
	result.Term = findTerm(state, term.ID)
	return result, nil
}

func findTerm(state *domain.MappingState, id string) *domain.Term {
	for i := range state.Terms {
		if state.Terms[i].ID == id {
			return &state.Terms[i]
		}
	}
	for i := range state.Quarantined {
		if state.Quarantined[i].ID == id {
			return &state.Quarantined[i]
		}
	}
	return nil
}
