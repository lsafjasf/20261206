package knowledge

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func (s *Service) CreateAnswer(req CreateAnswerRequest) (Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := validateAnswerRequest(req); err != nil {
		return Answer{}, err
	}
	ctx := normalizeContext(RequestContext{Region: req.Region, Purpose: req.Purpose})
	now := s.nowTime()
	ids := cleanSourceIDs(req.SourceIDs)

	statuses := make([]SourceStatus, 0, len(ids))
	for _, id := range ids {
		src, ok := s.sourceByID(id)
		if !ok {
			return Answer{}, badRequest("source_not_found", fmt.Sprintf("来源 %q 不存在", id))
		}
		statuses = append(statuses, evaluateSource(src, s.catalog, ctx, now, s.warnWindow, s.answers))
	}

	batchID := strings.TrimSpace(req.BatchID)
	if batchID == "" {
		batchID = newID("bat_")
	} else if err := validateBatchID(batchID); err != nil {
		return Answer{}, badRequest("invalid_batch_id", err.Error())
	}
	batch, err := s.prepareBatch(batchID, ctx, now)
	if err != nil {
		return Answer{}, err
	}
	batch.Snapshot = mergeSnapshot(batch.Snapshot, statuses)
	batch.Revision = s.catalog.Revision
	batch.UpdatedAt = now

	requestID := newID("req_")
	var blocked []SourceStatus
	for _, status := range statuses {
		if !status.Allowed {
			blocked = append(blocked, status)
		}
	}
	if len(blocked) > 0 {
		batch.Decisions = append(batch.Decisions, Decision{
			RequestID:      requestID,
			Kind:           "answer",
			State:          "blocked",
			At:             now,
			Query:          strings.TrimSpace(req.Query),
			SourceIDs:      ids,
			BlockedSources: statusSourceIDs(blocked),
		})
		if err := s.persistBatch(batch); err != nil {
			return Answer{}, internalError(err)
		}
		response := buildBlockedResponse(requestID, batch.BatchID, ctx, statuses, blocked)
		return Answer{}, &APIError{
			Status:  409,
			Code:    "license_blocked",
			Message: "新的生成请求因来源许可过期、受限或冲突而被阻止",
			Details: response,
		}
	}

	answer := s.buildAnswer(req, ctx, now, requestID, batch.BatchID, statuses)
	s.answers = append(s.answers, answer)
	if err := s.persistAnswers(); err != nil {
		s.answers = s.answers[:len(s.answers)-1]
		return Answer{}, internalError(err)
	}

	batch.Decisions = append(batch.Decisions, Decision{
		RequestID: requestID,
		AuditID:   answer.AuditID,
		Kind:      "answer",
		State:     "created",
		At:        now,
		Query:     answer.Query,
		SourceIDs: ids,
	})
	if err := s.persistBatch(batch); err != nil {
		s.answers = s.answers[:len(s.answers)-1]
		_ = s.persistAnswers()
		return Answer{}, internalError(err)
	}
	return cloneAnswer(answer), nil
}

func (s *Service) CreateConfirmations(req ConfirmationRequest) (ConfirmationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := validateConfirmationRequest(req); err != nil {
		return ConfirmationResult{}, err
	}
	ctx := normalizeContext(RequestContext{Region: req.Region, Purpose: req.Purpose})
	now := s.nowTime()
	batchID := strings.TrimSpace(req.BatchID)
	if batchID == "" {
		batchID = newID("bat_")
	} else if err := validateBatchID(batchID); err != nil {
		return ConfirmationResult{}, badRequest("invalid_batch_id", err.Error())
	}
	batch, err := s.prepareBatch(batchID, ctx, now)
	if err != nil {
		return ConfirmationResult{}, err
	}

	statuses := make([]SourceStatus, 0, len(req.Items))
	statusByID := make(map[string]SourceStatus, len(req.Items))
	for _, item := range req.Items {
		id := strings.TrimSpace(item.SourceID)
		if status, ok := statusByID[id]; ok {
			statuses = append(statuses, status)
			continue
		}
		src, ok := s.sourceByID(id)
		if !ok {
			return ConfirmationResult{}, badRequest("source_not_found", fmt.Sprintf("来源 %q 不存在", id))
		}
		status := evaluateSource(src, s.catalog, ctx, now, s.warnWindow, s.answers)
		statusByID[id] = status
		statuses = append(statuses, status)
	}

	var confirmations []Confirmation
	for _, item := range req.Items {
		status := statusByID[strings.TrimSpace(item.SourceID)]
		codes := warningCodes(status.Warnings)
		if code := strings.TrimSpace(item.WarningCode); code != "" {
			codes = append(codes, code)
		}
		codes = uniqueStrings(codes)
		licenses := status.ApplicableLicenses
		if len(licenses) == 0 {
			licenses = status.AllLicenses
		}
		note := strings.TrimSpace(item.Note)
		if note == "" {
			note = strings.TrimSpace(req.Note)
		}
		confirmation := Confirmation{
			ID:             newID("cfm_"),
			BatchID:        batch.BatchID,
			SourceID:       status.Source.ID,
			SourceTitle:    status.Source.Title,
			Region:         ctx.Region,
			Purpose:        ctx.Purpose,
			State:          status.State,
			WarningCodes:   codes,
			LicenseIDs:     licenseIDs(licenses),
			AcknowledgedBy: strings.TrimSpace(req.AcknowledgedBy),
			Note:           note,
			CreatedAt:      now,
		}
		confirmations = append(confirmations, confirmation)
	}

	batch.Snapshot = mergeSnapshot(batch.Snapshot, statuses)
	batch.Confirmations = append(batch.Confirmations, confirmations...)
	batch.Revision = s.catalog.Revision
	batch.UpdatedAt = now
	if err := s.persistBatch(batch); err != nil {
		return ConfirmationResult{}, internalError(err)
	}
	return ConfirmationResult{
		Batch:         cloneBatch(batch),
		Confirmations: append([]Confirmation(nil), confirmations...),
	}, nil
}

func (s *Service) prepareBatch(batchID string, ctx RequestContext, now time.Time) (Batch, error) {
	if existing, ok := s.batches[batchID]; ok {
		if existing.Region != ctx.Region || existing.Purpose != ctx.Purpose {
			return Batch{}, conflict("batch_scope_mismatch",
				"同一批次只能对应一个地区/用途组合")
		}
		existing.UpdatedAt = now
		return cloneBatch(existing), nil
	}
	return Batch{
		BatchID:       batchID,
		CreatedAt:     now,
		UpdatedAt:     now,
		Revision:      s.catalog.Revision,
		Region:        ctx.Region,
		Purpose:       ctx.Purpose,
		Snapshot:      []SourceStatus{},
		Confirmations: []Confirmation{},
		Decisions:     []Decision{},
	}, nil
}

func (s *Service) buildAnswer(req CreateAnswerRequest, ctx RequestContext, now time.Time, requestID, batchID string, statuses []SourceStatus) Answer {
	answer := Answer{
		AuditID:   newID("ans_"),
		RequestID: requestID,
		BatchID:   batchID,
		Requester: strings.TrimSpace(req.Requester),
		CreatedAt: now,
		Revision:  s.catalog.Revision,
		Query:     strings.TrimSpace(req.Query),
		Region:    ctx.Region,
		Purpose:   ctx.Purpose,
	}
	if answer.Requester == "" {
		answer.Requester = "local"
	}
	var titles []string
	for _, status := range statuses {
		licenses := status.ApplicableLicenses
		if len(licenses) == 0 {
			licenses = status.AllLicenses
		}
		answer.Sources = append(answer.Sources, CitedSource{
			SourceID:     status.Source.ID,
			Title:        status.Source.Title,
			ContentKey:   status.Source.ContentKey,
			State:        status.State,
			LicenseIDs:   licenseIDs(licenses),
			Licenses:     cloneLicenses(licenses),
			Alternatives: cloneAlternatives(status.Alternatives),
		})
		titles = append(titles, status.Source.Title)
		answer.Warnings = mergeWarnings(answer.Warnings, status.Warnings)
		answer.Alternatives = mergeAlternatives(answer.Alternatives, status.Alternatives)
		answer.Conflicts = mergeConflicts(answer.Conflicts, status.Conflicts)
	}
	answer.Text = buildAnswerText(answer.Query, titles, ctx, answer.Revision, len(answer.Conflicts))
	return answer
}

func buildBlockedResponse(requestID, batchID string, ctx RequestContext, statuses, blocked []SourceStatus) *BlockedResponse {
	response := &BlockedResponse{
		Error:     "license_blocked",
		Message:   "新的生成请求因来源许可过期、受限或冲突而被阻止",
		RequestID: requestID,
		BatchID:   batchID,
		Region:    ctx.Region,
		Purpose:   ctx.Purpose,
	}
	for _, status := range blocked {
		licenses := status.ApplicableLicenses
		if len(licenses) == 0 {
			licenses = status.AllLicenses
		}
		response.BlockedSources = append(response.BlockedSources, BlockedSource{
			SourceID:     status.Source.ID,
			Title:        status.Source.Title,
			State:        status.State,
			Reasons:      blockReasons(status),
			ExpiresAt:    status.ExpiresAt,
			LicenseIDs:   licenseIDs(licenses),
			Licenses:     cloneLicenses(licenses),
			Alternatives: cloneAlternatives(status.Alternatives),
		})
		response.Alternatives = mergeAlternatives(response.Alternatives, status.Alternatives)
	}
	for _, status := range statuses {
		response.Warnings = mergeWarnings(response.Warnings, status.Warnings)
	}
	return response
}

func buildAnswerText(query string, titles []string, ctx RequestContext, revision, conflicts int) string {
	titleText := strings.Join(titles, "、")
	text := fmt.Sprintf("本地 mock 生成结果：针对 %q，基于 %d 个已许可来源（%s）整理。地区：%s；用途：%s；许可修订：%d。",
		query, len(titles), titleText, ctx.Region, ctx.Purpose, revision)
	if conflicts > 0 {
		text += " 检测到同一内容的不同许可来源，答案并列保留全部来源，未做合并或覆盖。"
	}
	return text
}

func validateAnswerRequest(req CreateAnswerRequest) error {
	if strings.TrimSpace(req.Query) == "" {
		return badRequest("invalid_query", "query 不能为空")
	}
	if len(req.Query) > 4000 {
		return badRequest("invalid_query", "query 长度不能超过 4000 字节")
	}
	if len(req.SourceIDs) == 0 {
		return badRequest("missing_sources", "source_ids 至少需要一个来源")
	}
	if len(req.SourceIDs) > 20 {
		return badRequest("too_many_sources", "source_ids 最多支持 20 个来源")
	}
	for _, id := range req.SourceIDs {
		if strings.TrimSpace(id) == "" {
			return badRequest("invalid_source_id", "source_ids 不能包含空值")
		}
	}
	if len(req.Requester) > 100 {
		return badRequest("invalid_requester", "requester 长度不能超过 100 字节")
	}
	return nil
}

func validateConfirmationRequest(req ConfirmationRequest) error {
	if strings.TrimSpace(req.AcknowledgedBy) == "" {
		return badRequest("missing_actor", "acknowledged_by 不能为空")
	}
	if len(req.AcknowledgedBy) > 100 {
		return badRequest("invalid_actor", "acknowledged_by 长度不能超过 100 字节")
	}
	if len(req.Items) == 0 {
		return badRequest("missing_items", "items 至少需要一条确认记录")
	}
	if len(req.Items) > 100 {
		return badRequest("too_many_items", "items 最多支持 100 条")
	}
	for _, item := range req.Items {
		if strings.TrimSpace(item.SourceID) == "" {
			return badRequest("invalid_source_id", "确认项缺少 source_id")
		}
	}
	if len(req.Note) > 500 {
		return badRequest("invalid_note", "note 长度不能超过 500 字节")
	}
	return nil
}

func cleanSourceIDs(ids []string) []string {
	result := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func statusSourceIDs(statuses []SourceStatus) []string {
	result := make([]string, 0, len(statuses))
	for _, status := range statuses {
		result = append(result, status.Source.ID)
	}
	return result
}

func warningCodes(warnings []Warning) []string {
	result := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		result = append(result, warning.Code)
	}
	return uniqueStrings(result)
}

func mergeSnapshot(existing, incoming []SourceStatus) []SourceStatus {
	result := append([]SourceStatus(nil), existing...)
	for _, status := range incoming {
		replaced := false
		for i := range result {
			if result[i].Source.ID == status.Source.ID {
				result[i] = status
				replaced = true
				break
			}
		}
		if !replaced {
			result = append(result, status)
		}
	}
	return result
}

func mergeWarnings(existing, incoming []Warning) []Warning {
	result := append([]Warning(nil), existing...)
	seen := make(map[string]struct{}, len(result))
	for _, warning := range result {
		seen[warningKey(warning)] = struct{}{}
	}
	for _, warning := range incoming {
		key := warningKey(warning)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, warning)
	}
	return result
}

func warningKey(warning Warning) string {
	ids := append([]string(nil), warning.LicenseIDs...)
	sort.Strings(ids)
	return warning.Code + "|" + warning.SourceID + "|" + warning.Message + "|" + strings.Join(ids, ",")
}

func mergeAlternatives(existing, incoming []Alternative) []Alternative {
	result := append([]Alternative(nil), existing...)
	seen := make(map[string]struct{}, len(result))
	for _, alt := range result {
		seen[alternativeKey(alt)] = struct{}{}
	}
	for _, alt := range incoming {
		key := alternativeKey(alt)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, alt)
	}
	return result
}

func alternativeKey(alt Alternative) string {
	if alt.ID != "" {
		return alt.ID
	}
	return alt.Title + "|" + alt.URL
}

func mergeConflicts(existing, incoming []LicenseConflict) []LicenseConflict {
	result := cloneConflicts(existing)
	seen := make(map[string]struct{}, len(result))
	for _, conflict := range result {
		seen[conflictKey(conflict)] = struct{}{}
	}
	for _, conflict := range incoming {
		key := conflictKey(conflict)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, conflict)
	}
	return result
}

func conflictKey(conflict LicenseConflict) string {
	sources := append([]string(nil), conflict.SourceIDs...)
	licenses := append([]string(nil), conflict.LicenseIDs...)
	sort.Strings(sources)
	sort.Strings(licenses)
	return conflict.ContentKey + "|" + strings.Join(sources, ",") + "|" + strings.Join(licenses, ",")
}
