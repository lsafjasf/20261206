package dictionary

import (
	"fmt"
	"time"

	"termsvc/internal/domain"
)

// ApprovalRequest drives the audited approval entry point.
type ApprovalRequest struct {
	LanguagePair         string  `json:"languagePair"`
	Domain               string  `json:"domain"`
	TermID               string  `json:"termId"`
	Action               string  `json:"action"`
	Actor                string  `json:"actor"`
	Note                 string  `json:"note,omitempty"`
	PreferredTranslation string  `json:"preferredTranslation,omitempty"`
	NewConfidence        float64 `json:"newConfidence,omitempty"`
}

// ApprovalResult is returned by every approval action.
type ApprovalResult struct {
	Term    *domain.Term           `json:"term"`
	Archive *domain.VersionArchive `json:"archive,omitempty"`
}

// Approve executes an audited approval action.
func (s *Service) Approve(req ApprovalRequest) (*ApprovalResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.LoadMapping(req.LanguagePair, req.Domain)
	if err != nil {
		return nil, fmt.Errorf("%w: %s/%s", ErrMappingNotFound, req.LanguagePair, req.Domain)
	}

	switch req.Action {
	case domain.ActionPromote:
		return s.approvePromote(state, req)
	case domain.ActionLock:
		return s.approveLock(state, req)
	case domain.ActionReject:
		return s.approveReject(state, req)
	default:
		return nil, fmt.Errorf("unknown approval action %q", req.Action)
	}
}

func (s *Service) approvePromote(state *domain.MappingState, req ApprovalRequest) (*ApprovalResult, error) {
	idx := indexOf(state.Quarantined, req.TermID)
	if idx < 0 {
		return nil, fmt.Errorf("%w: %s is not quarantined", ErrTermNotFound, req.TermID)
	}
	term := state.Quarantined[idx]
	term.Status = domain.StatusPending
	if req.NewConfidence >= ConfidenceThreshold {
		term.Confidence = req.NewConfidence
	}
	term.UpdatedAt = time.Now().UTC()
	state.Quarantined = append(state.Quarantined[:idx], state.Quarantined[idx+1:]...)
	state.Terms = append(state.Terms, term)
	state.UpdatedAt = term.UpdatedAt

	auditID, err := s.audit(req, "promote-quarantined", map[string]any{
		"confidence": term.Confidence,
	})
	if err != nil {
		return nil, err
	}
	archive, err := s.commit(state, domain.TriggerPromote, auditID, s.rollbackPoint(state), term.Surfaces())
	if err != nil {
		return nil, err
	}
	return &ApprovalResult{Term: findTerm(state, term.ID), Archive: archive}, nil
}

func (s *Service) approveLock(state *domain.MappingState, req ApprovalRequest) (*ApprovalResult, error) {
	term := findTerm(state, req.TermID)
	if term == nil {
		return nil, fmt.Errorf("%w: %s", ErrTermNotFound, req.TermID)
	}
	if term.Status == domain.StatusQuarantined {
		return nil, fmt.Errorf("%w: %s is quarantined; promote it first", ErrLowConfidence, req.TermID)
	}
	if term.Status == domain.StatusLocked {
		return nil, fmt.Errorf("%w: %s", ErrAlreadyLocked, req.TermID)
	}

	preferred := req.PreferredTranslation
	if preferred == "" {
		if len(term.Candidates) == 0 {
			return nil, ErrNoCandidates
		}
		preferred = term.Candidates[0].Translation
	}
	if !candidateExists(term, preferred) {
		return nil, fmt.Errorf("preferred translation %q is not among candidates", preferred)
	}

	surfaces := term.Surfaces()
	term.Preferred = preferred
	term.Status = domain.StatusLocked
	term.Version = state.Version + 1
	term.UpdatedAt = time.Now().UTC()
	state.UpdatedAt = term.UpdatedAt

	auditID, err := s.audit(req, "lock-preferred", map[string]any{
		"preferred": preferred,
		"surfaces":  surfaces,
	})
	if err != nil {
		return nil, err
	}
	archive, err := s.commit(state, domain.TriggerLock, auditID, s.rollbackPoint(state), surfaces)
	if err != nil {
		return nil, err
	}
	return &ApprovalResult{Term: findTerm(state, term.ID), Archive: archive}, nil
}

func (s *Service) approveReject(state *domain.MappingState, req ApprovalRequest) (*ApprovalResult, error) {
	if idx := indexOf(state.Quarantined, req.TermID); idx >= 0 {
		surfaces := append([]string(nil), state.Quarantined[idx].Surfaces()...)
		state.Quarantined = append(state.Quarantined[:idx], state.Quarantined[idx+1:]...)
		return s.finishReject(state, req, surfaces)
	} else {
		term := findTerm(state, req.TermID)
		if term == nil {
			return nil, fmt.Errorf("%w: %s", ErrTermNotFound, req.TermID)
		}
		surfaces := term.Surfaces()
		term.Status = domain.StatusRejected
		term.UpdatedAt = time.Now().UTC()
		return s.finishReject(state, req, surfaces)
	}
}

func (s *Service) finishReject(state *domain.MappingState, req ApprovalRequest, surfaces []string) (*ApprovalResult, error) {
	state.UpdatedAt = time.Now().UTC()
	auditID, err := s.audit(req, "reject", nil)
	if err != nil {
		return nil, err
	}
	archive, err := s.commit(state, "reject", auditID, s.rollbackPoint(state), surfaces)
	if err != nil {
		return nil, err
	}
	return &ApprovalResult{Term: findTerm(state, req.TermID), Archive: archive}, nil
}

func (s *Service) audit(req ApprovalRequest, action string, detail map[string]any) (string, error) {
	audits, err := s.store.LoadAudits()
	if err != nil {
		return "", err
	}
	id := fmt.Sprintf("audit-%d", len(audits)+1)
	audits = append(audits, domain.AuditEntry{
		ID:           id,
		Time:         time.Now().UTC(),
		Actor:        req.Actor,
		Action:       action,
		LanguagePair: req.LanguagePair,
		Domain:       req.Domain,
		TermID:       req.TermID,
		Note:         req.Note,
		Detail:       detail,
	})
	if err := s.store.SaveAudits(audits); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) rollbackPoint(state *domain.MappingState) *domain.RollbackPoint {
	if state.Version == 0 {
		return nil
	}
	return &domain.RollbackPoint{Version: state.Version}
}

func indexOf(terms []domain.Term, id string) int {
	for i := range terms {
		if terms[i].ID == id {
			return i
		}
	}
	return -1
}

func candidateExists(term *domain.Term, translation string) bool {
	for _, c := range term.Candidates {
		if c.Translation == translation {
			return true
		}
	}
	return false
}
