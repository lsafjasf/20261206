package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"claim-timeline/internal/domain"
)

var (
	ErrClaimNotFound     = errors.New("claim not found")
	ErrIncompatibleMerge = errors.New("claims cannot be merged")
	ErrEvidenceNotFound  = errors.New("evidence not found")
	ErrSplitNeedsGroups  = errors.New("at least two split groups are required")
)

type MergeRequest struct {
	TargetClaimID string   `json:"targetClaimId"`
	SourceClaimID string   `json:"sourceClaimId"`
	Actor         string   `json:"actor"`
	Reason        string   `json:"reason"`
	EvidenceIDs   []string `json:"evidenceIds,omitempty"`
}

type SplitRequest struct {
	ClaimID string     `json:"claimId"`
	Actor   string     `json:"actor"`
	Reason  string     `json:"reason"`
	Groups  [][]string `json:"groups"`
}

type ConfirmRequest struct {
	ClaimID    string `json:"claimId"`
	Actor      string `json:"actor"`
	Conclusion string `json:"conclusion"`
	Note       string `json:"note,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func (s *Service) Merge(request MergeRequest) ([]*domain.Claim, domain.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	target := s.findClaimByIDLocked(request.TargetClaimID)
	source := s.findClaimByIDLocked(request.SourceClaimID)
	if target == nil || source == nil || target.ID == source.ID {
		return nil, domain.Operation{}, ErrClaimNotFound
	}
	if len(request.EvidenceIDs) == 0 {
		return nil, domain.Operation{}, errors.New("evidenceIds are required so independent claims are not force-merged wholesale")
	}
	if err := validateMerge(target, source, request.EvidenceIDs); err != nil {
		return nil, domain.Operation{}, err
	}

	before := []*domain.Claim{deepCopy(target), deepCopy(source)}
	selected := map[string]bool{}
	for _, id := range request.EvidenceIDs {
		selected[id] = true
	}
	moved := make([]domain.Evidence, 0, len(source.Evidence))
	remaining := make([]domain.Evidence, 0, len(source.Evidence))
	for _, evidence := range source.Evidence {
		if len(selected) == 0 || selected[evidence.RecordID] {
			moved = append(moved, evidence)
		} else {
			remaining = append(remaining, evidence)
		}
	}
	if len(moved) == 0 {
		return nil, domain.Operation{}, ErrEvidenceNotFound
	}

	target.Evidence = append(target.Evidence, moved...)
	target.MergedFrom = uniqueStrings(append(target.MergedFrom, source.ID))
	if source.Review != nil {
		target.Diagnostics = append(target.Diagnostics, domain.Diagnostic{
			At:           s.clock(),
			Code:         "SOURCE_REVIEW_PRESERVED",
			Message:      "source claim had a human review; it remains in the operation history and was not overwritten",
			EvidenceID:   sortedEvidenceIDs(moved),
			RelatedClaim: source.ID,
		})
	}
	sort.SliceStable(target.Evidence, func(i, j int) bool {
		return target.Evidence[i].ReceivedAt.Before(target.Evidence[j].ReceivedAt)
	})
	target.TimelineVersions = buildTimelineVersions(target.Evidence)
	refreshConflicts(target, s.clock())
	target.UpdatedAt = s.clock()

	result := []*domain.Claim{}
	if len(remaining) == 0 {
		s.removeClaimLocked(source.ID)
	} else {
		source.Evidence = remaining
		source.TimelineVersions = buildTimelineVersions(source.Evidence)
		refreshConflicts(source, s.clock())
		source.UpdatedAt = s.clock()
		result = append(result, source)
	}
	s.refreshCrossClaimDiagnostics(s.clock())
	result = append([]*domain.Claim{target}, result...)
	after := deepCopy(result)
	operation := s.addOperationLocked("merge", request.Actor, request.Reason, []string{target.ID, source.ID}, before, after)
	if err := s.saveLocked(); err != nil {
		return nil, domain.Operation{}, err
	}
	return result, operation, nil
}

func validateMerge(target, source *domain.Claim, selectedIDs []string) error {
	if target.SubjectID != source.SubjectID || target.EventType != source.EventType || target.Location != source.Location {
		return fmt.Errorf("%w: subject, event type, and location must match", ErrIncompatibleMerge)
	}
	targetTimes := timelineKeySet(target)
	for _, evidence := range source.Evidence {
		if !selectedEvidence(evidence.RecordID, selectedIDs) {
			continue
		}
		key := timelineKey(evidence.EventTime)
		if _, exists := targetTimes[key]; !exists {
			return fmt.Errorf("%w: different event-time versions cannot be force-merged (%s)", ErrIncompatibleMerge, key)
		}
	}
	return nil
}

func selectedEvidence(recordID string, selected []string) bool {
	for _, id := range selected {
		if id == recordID {
			return true
		}
	}
	return false
}

func timelineKeySet(claim *domain.Claim) map[string]bool {
	result := map[string]bool{}
	for _, versions := range claim.TimelineVersions {
		result[timelineKey(versions.EventTime)] = true
	}
	return result
}

func (s *Service) Split(request SplitRequest) ([]*domain.Claim, domain.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	original := s.findClaimByIDLocked(request.ClaimID)
	if original == nil {
		return nil, domain.Operation{}, ErrClaimNotFound
	}
	if len(request.Groups) < 2 {
		return nil, domain.Operation{}, ErrSplitNeedsGroups
	}

	evidenceByID := map[string]domain.Evidence{}
	for _, evidence := range original.Evidence {
		evidenceByID[evidence.RecordID] = evidence
	}
	assigned := map[string]bool{}
	groups := make([][]domain.Evidence, len(request.Groups))
	for groupIndex, ids := range request.Groups {
		for _, id := range ids {
			evidence, ok := evidenceByID[id]
			if !ok {
				return nil, domain.Operation{}, fmt.Errorf("%w: %s", ErrEvidenceNotFound, id)
			}
			if assigned[id] {
				return nil, domain.Operation{}, fmt.Errorf("evidence assigned more than once: %s", id)
			}
			assigned[id] = true
			groups[groupIndex] = append(groups[groupIndex], evidence)
		}
	}
	if len(assigned) != len(original.Evidence) {
		return nil, domain.Operation{}, errors.New("every evidence record must be assigned exactly once")
	}

	before := deepCopy(original)
	created := make([]*domain.Claim, 0, len(groups))
	for groupIndex, evidenceGroup := range groups {
		first := evidenceGroup[0]
		claim := &domain.Claim{
			ID:              s.nextID("claim"),
			Signature:       claimSignatureFromEvidence(first),
			SubjectID:       first.Subject.ID,
			SubjectName:     first.Subject.DisplayName,
			EventType:       first.EventType,
			Location:        first.Location,
			NormalizedClaim: normalizeText(first.ClaimText),
			Status:          domain.StatusOpen,
			Evidence:        evidenceGroup,
			CreatedAt:       s.clock(),
			UpdatedAt:       s.clock(),
		}
		claim.TimelineVersions = buildTimelineVersions(claim.Evidence)
		refreshConflicts(claim, s.clock())
		if groupIndex == 0 {
			claim.ID = original.ID
			claim.CreatedAt = original.CreatedAt
			claim.MergedFrom = original.MergedFrom
			claim.ReviewHistoryIDs = append([]string(nil), original.ReviewHistoryIDs...)
			s.replaceClaimLocked(claim)
			created = append(created, claim)
		} else {
			s.data.Claims = append(s.data.Claims, claim)
			created = append(created, claim)
		}
	}
	s.refreshCrossClaimDiagnostics(s.clock())
	after := deepCopy(created)
	operation := s.addOperationLocked("split", request.Actor, request.Reason, claimIDs(created), before, after)
	if err := s.saveLocked(); err != nil {
		return nil, domain.Operation{}, err
	}
	return created, operation, nil
}

func (s *Service) Confirm(request ConfirmRequest) (*domain.Claim, domain.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	claim := s.findClaimByIDLocked(request.ClaimID)
	if claim == nil {
		return nil, domain.Operation{}, ErrClaimNotFound
	}
	if request.Actor == "" || request.Conclusion == "" {
		return nil, domain.Operation{}, errors.New("actor and conclusion are required")
	}
	before := deepCopy(claim)
	now := s.clock()
	claim.Review = &domain.Review{
		ReviewID:   s.nextID("review"),
		Actor:      request.Actor,
		Conclusion: request.Conclusion,
		Note:       request.Note,
		At:         now,
	}
	s.data.Reviews = append(s.data.Reviews, *claim.Review)
	claim.ReviewHistoryIDs = append(claim.ReviewHistoryIDs, claim.Review.ReviewID)
	claim.Status = domain.StatusConfirmed
	claim.UpdatedAt = now
	after := deepCopy(claim)
	operation := s.addOperationLocked("confirm", request.Actor, request.Reason, []string{claim.ID}, before, after)
	if err := s.saveLocked(); err != nil {
		return nil, domain.Operation{}, err
	}
	return after, operation, nil
}

func (s *Service) findClaimByIDLocked(id string) *domain.Claim {
	for _, claim := range s.data.Claims {
		if claim.ID == id {
			return claim
		}
	}
	return nil
}

func (s *Service) removeClaimLocked(id string) {
	for index, claim := range s.data.Claims {
		if claim.ID == id {
			s.data.Claims = append(s.data.Claims[:index], s.data.Claims[index+1:]...)
			return
		}
	}
}

func (s *Service) replaceClaimLocked(replacement *domain.Claim) {
	for index, claim := range s.data.Claims {
		if claim.ID == replacement.ID {
			s.data.Claims[index] = replacement
			return
		}
	}
}

func claimSignatureFromEvidence(evidence domain.Evidence) string {
	return strings.Join([]string{
		evidence.Subject.ID,
		evidence.EventType,
		evidence.Location,
		normalizeText(evidence.ClaimText),
	}, "|")
}

func claimIDs(claims []*domain.Claim) []string {
	ids := make([]string, 0, len(claims))
	for _, claim := range claims {
		ids = append(ids, claim.ID)
	}
	return ids
}
