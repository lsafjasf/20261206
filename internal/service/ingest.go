package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"claim-timeline/internal/domain"
)

var ErrDuplicateRecord = errors.New("record already exists")

func (s *Service) Ingest(input domain.RecordInput, reason string) (*domain.Claim, domain.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := validateInput(input); err != nil {
		return nil, domain.Operation{}, err
	}
	if input.RecordID == "" {
		input.RecordID = "rec-" + newID()
	}
	for _, existing := range s.data.Records {
		if existing.RecordID == input.RecordID {
			return nil, domain.Operation{}, fmt.Errorf("%w: %s", ErrDuplicateRecord, input.RecordID)
		}
	}

	now := s.clock()
	evidence := domain.Evidence{
		RecordID:    input.RecordID,
		Source:      input.Source,
		SourceURL:   input.SourceURL,
		Subject:     input.Subject,
		EventType:   input.EventType,
		Location:    input.Location,
		EventTime:   cloneTime(input.EventTime),
		PublishedAt: cloneTime(input.PublishedAt),
		ObservedAt:  cloneTime(input.ObservedAt),
		ClaimText:   input.ClaimText,
		Conclusion:  input.Conclusion,
		RawText:     input.RawText,
		Attributes:  cloneAttributes(input.Attributes),
		ReceivedAt:  now,
	}

	claim := s.findClaim(input)
	var before *domain.Claim
	if claim != nil {
		before = deepCopy(claim)
	} else {
		claim = s.newClaim(input, now)
		s.data.Claims = append(s.data.Claims, claim)
	}

	claim.Evidence = append(claim.Evidence, evidence)
	sort.SliceStable(claim.Evidence, func(i, j int) bool {
		return claim.Evidence[i].ReceivedAt.Before(claim.Evidence[j].ReceivedAt)
	})
	claim.TimelineVersions = buildTimelineVersions(claim.Evidence)
	claim.UpdatedAt = now
	refreshConflicts(claim, now)
	s.refreshCrossClaimDiagnostics(now)

	reopened := false
	if claim.Review != nil {
		supersededAt := now
		claim.Review.SupersededAt = &supersededAt
		claim.Review.SupersededReason = "new evidence reopened the affected claim; the human conclusion remains preserved"
		claim.Status = domain.StatusReopened
		reopened = true
		diagnosticCode := "HUMAN_CONCLUSION_PRESERVED"
		diagnosticMessage := "new evidence reopened the claim but did not overwrite the human conclusion"
		if hasNewEvidenceConflict(claim, input) {
			diagnosticCode = "HUMAN_CONCLUSION_PRESERVED_WITH_CONFLICT"
			diagnosticMessage = "new conflicting evidence reopened the claim but did not overwrite the human conclusion"
		}
		claim.Diagnostics = append(claim.Diagnostics, domain.Diagnostic{
			At:           now,
			Code:         diagnosticCode,
			Message:      diagnosticMessage,
			EvidenceID:   []string{input.RecordID},
			RelatedClaim: claim.ID,
		})
	} else if claim.Review == nil {
		claim.Status = domain.StatusOpen
	}

	s.data.Records = append(s.data.Records, evidence)
	action := "ingest"
	if reopened {
		action = "ingest.reopen"
	}
	afterCopy := deepCopy(claim)
	operation := s.addOperationLocked(action, "system", reason, []string{claim.ID, input.RecordID}, before, afterCopy)
	if err := s.saveLocked(); err != nil {
		return nil, domain.Operation{}, err
	}
	return afterCopy, operation, nil
}

func validateInput(input domain.RecordInput) error {
	if strings.TrimSpace(input.Source) == "" {
		return errors.New("source is required")
	}
	if strings.TrimSpace(input.Subject.ID) == "" || strings.TrimSpace(input.Subject.DisplayName) == "" {
		return errors.New("subject id and display name are required")
	}
	if strings.TrimSpace(input.EventType) == "" {
		return errors.New("event type is required")
	}
	if strings.TrimSpace(input.ClaimText) == "" {
		return errors.New("claim text is required")
	}
	if strings.TrimSpace(input.RawText) == "" {
		return errors.New("raw text is required")
	}
	return nil
}

func (s *Service) findClaim(input domain.RecordInput) *domain.Claim {
	signature := claimSignature(input)
	for _, claim := range s.data.Claims {
		if claim.Signature == signature {
			return claim
		}
	}
	return nil
}

func (s *Service) newClaim(input domain.RecordInput, now time.Time) *domain.Claim {
	return &domain.Claim{
		ID:              s.nextID("claim"),
		Signature:       claimSignature(input),
		SubjectID:       input.Subject.ID,
		SubjectName:     input.Subject.DisplayName,
		EventType:       input.EventType,
		Location:        input.Location,
		NormalizedClaim: normalizeText(input.ClaimText),
		Status:          domain.StatusOpen,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func buildTimelineVersions(evidence []domain.Evidence) []domain.TimelineVersion {
	indexes := map[string]int{}
	versions := make([]domain.TimelineVersion, 0)
	for _, item := range evidence {
		key := timelineKey(item.EventTime)
		position, ok := indexes[key]
		if !ok {
			indexes[key] = len(versions)
			versions = append(versions, domain.TimelineVersion{EventTime: cloneTime(item.EventTime), EvidenceIDs: []string{item.RecordID}})
			continue
		}
		versions[position].EvidenceIDs = append(versions[position].EvidenceIDs, item.RecordID)
	}
	for i := range versions {
		sort.Strings(versions[i].EvidenceIDs)
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].EventTime == nil {
			return false
		}
		if versions[j].EventTime == nil {
			return true
		}
		return versions[i].EventTime.Before(*versions[j].EventTime)
	})
	return versions
}

func refreshConflicts(claim *domain.Claim, now time.Time) {
	claim.Conflicts = nil
	conflictByKey := map[string]domain.Conflict{}
	for i := 0; i < len(claim.Evidence); i++ {
		for j := i + 1; j < len(claim.Evidence); j++ {
			left := claim.Evidence[i]
			right := claim.Evidence[j]
			addConflict := func(code, field, message string) {
				key := code + "|" + field
				conflict, ok := conflictByKey[key]
				if !ok {
					conflict = domain.Conflict{Code: code, Field: field, Message: message, EvidenceID: []string{}}
				}
				conflict.EvidenceID = uniqueStrings(append(conflict.EvidenceID, left.RecordID, right.RecordID))
				conflictByKey[key] = conflict
			}
			if !sameEventTime(left.EventTime, right.EventTime) {
				addConflict("TIMELINE_MISMATCH", "eventTime", "evidence describes different event-time versions and remains split on the timeline")
			}
			if normalizeText(left.Conclusion) != normalizeText(right.Conclusion) {
				addConflict("CONCLUSION_MISMATCH", "conclusion", "evidence reaches different conclusions; all original wording is retained")
			}
			if normalizeText(left.Subject.DisplayName) == normalizeText(right.Subject.DisplayName) && left.Subject.ID != right.Subject.ID {
				addConflict("SAME_NAME_SUBJECT", "subject", "same display name refers to different subject IDs")
			}
		}
	}
	for _, conflict := range conflictByKey {
		claim.Conflicts = append(claim.Conflicts, conflict)
	}
	sort.Slice(claim.Conflicts, func(i, j int) bool {
		return claim.Conflicts[i].Code < claim.Conflicts[j].Code
	})
}

func (s *Service) refreshCrossClaimDiagnostics(now time.Time) {
	claims := s.data.Claims
	byDisplayName := map[string][]*domain.Claim{}
	for _, claim := range claims {
		name := normalizeText(claim.SubjectName)
		if name != "" {
			byDisplayName[name] = append(byDisplayName[name], claim)
		}
	}

	diagnostics := make([]domain.Diagnostic, 0)
	for _, groupedClaims := range byDisplayName {
		subjectIDs := map[string]bool{}
		claimIDs := make([]string, 0, len(groupedClaims))
		for _, claim := range groupedClaims {
			if !subjectIDs[claim.SubjectID] {
				subjectIDs[claim.SubjectID] = true
			}
			claimIDs = append(claimIDs, claim.ID)
		}
		if len(subjectIDs) < 2 {
			continue
		}
		sort.Strings(claimIDs)
		diagnostics = append(diagnostics, domain.Diagnostic{
			At:           now,
			Code:         "SAME_NAME_DIFFERENT_SUBJECT",
			Message:      "claims share a display name but use different stable subject IDs, so they remain separate claims",
			EvidenceID:   nil,
			RelatedClaim: strings.Join(claimIDs, ","),
		})
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		return diagnostics[i].RelatedClaim < diagnostics[j].RelatedClaim
	})

	for _, claim := range claims {
		claim.Diagnostics = filterDiagnostics(claim.Diagnostics)
		for _, diagnostic := range diagnostics {
			if strings.Contains(diagnostic.RelatedClaim, claim.ID) {
				claim.Diagnostics = append(claim.Diagnostics, diagnostic)
			}
		}
	}

	s.data.CrossClaimDiagnostics = diagnostics
}

func filterDiagnostics(diagnostics []domain.Diagnostic) []domain.Diagnostic {
	filtered := make([]domain.Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Code != "SAME_NAME_DIFFERENT_SUBJECT" {
			filtered = append(filtered, diagnostic)
		}
	}
	return filtered
}

func hasNewEvidenceConflict(claim *domain.Claim, input domain.RecordInput) bool {
	for _, item := range claim.Evidence {
		if item.RecordID == input.RecordID {
			continue
		}
		if !sameEventTime(item.EventTime, input.EventTime) {
			return true
		}
		if normalizeText(item.Conclusion) != normalizeText(input.Conclusion) {
			return true
		}
	}
	return false
}

func sameEventTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.UTC().Equal(right.UTC())
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := value.UTC()
	return &copied
}

func cloneAttributes(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}
