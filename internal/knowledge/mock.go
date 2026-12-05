package knowledge

import (
	"fmt"
	"strings"
	"time"
)

func (s *Service) UpsertLicense(req UpsertLicenseRequest) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sourceID := strings.TrimSpace(req.SourceID)
	if sourceID == "" {
		return MockMutationResult{}, badRequest("missing_source_id", "source_id 不能为空")
	}
	src, ok := s.sourceByID(sourceID)
	if !ok {
		return MockMutationResult{}, badRequest("source_not_found", fmt.Sprintf("来源 %q 不存在", sourceID))
	}
	effect := strings.ToLower(strings.TrimSpace(req.Effect))
	if effect == "" {
		effect = EffectAllow
	}
	if effect != EffectAllow && effect != EffectDeny {
		return MockMutationResult{}, badRequest("invalid_effect", "effect 必须是 allow 或 deny")
	}
	now := s.nowTime()

	var before License
	var existing *License
	var isUpdate bool
	licenseID := strings.TrimSpace(req.LicenseID)
	if licenseID != "" {
		for i := range s.catalog.Licenses {
			if s.catalog.Licenses[i].ID == licenseID {
				existing = &s.catalog.Licenses[i]
				isUpdate = true
				break
			}
		}
		if existing != nil && existing.SourceID != sourceID {
			return MockMutationResult{}, badRequest("license_source_mismatch", "license_id 已属于另一个来源")
		}
	}
	if existing == nil {
		if licenseID == "" {
			licenseID = newID("lic_")
		}
		existing = &License{ID: licenseID, SourceID: sourceID, Version: 1, StartsAt: now}
	} else {
		before = *existing
		before.Regions = append([]string(nil), existing.Regions...)
		before.Purposes = append([]string(nil), existing.Purposes...)
	}

	next := *existing
	next.Effect = effect
	if len(req.Regions) > 0 {
		next.Regions = uniqueStrings(req.Regions)
	} else if len(next.Regions) == 0 {
		next.Regions = []string{"*"}
	}
	if len(req.Purposes) > 0 {
		next.Purposes = uniqueStrings(req.Purposes)
	} else if len(next.Purposes) == 0 {
		next.Purposes = []string{"*"}
	}
	if req.StartsAt != nil {
		next.StartsAt = req.StartsAt.UTC()
	}
	hasExpiry := false
	if req.ExpiresInHours != nil {
		next.ExpiresAt = now.Add(time.Duration(*req.ExpiresInHours * float64(time.Hour)))
		hasExpiry = true
	} else if req.ExpiresAt != nil {
		next.ExpiresAt = req.ExpiresAt.UTC()
		hasExpiry = true
	} else if !next.ExpiresAt.IsZero() {
		hasExpiry = true
	}
	if !hasExpiry {
		return MockMutationResult{}, badRequest("missing_expiry", "expires_at 或 expires_in_hours 必须提供")
	}
	if !next.ExpiresAt.IsZero() && next.ExpiresAt.Before(next.StartsAt) {
		return MockMutationResult{}, badRequest("invalid_expiry", "expires_at 不能早于 starts_at")
	}
	next.Note = strings.TrimSpace(req.Note)
	next.UpdatedAt = now
	next.Version++

	if isUpdate {
		next.ID = existing.ID
		next.Version = existing.Version + 1
	} else {
		next.ID = licenseID
		next.Version = 1
	}
	if isUpdate {
		for i := range s.catalog.Licenses {
			if s.catalog.Licenses[i].ID == before.ID {
				s.catalog.Licenses[i] = next
				break
			}
		}
	} else {
		s.catalog.Licenses = append(s.catalog.Licenses, next)
	}
	if err := s.persistCatalog(); err != nil {
		return MockMutationResult{}, internalError(err)
	}

	after := next
	event := LicenseEvent{
		EventID:         newID("evt_"),
		Kind:            "license_upsert",
		At:              now,
		Actor:           actorOrDefault(req.Actor),
		Reason:          "本地 mock 更新许可条款",
		SourceIDs:       []string{src.ID},
		Before:          []License{before},
		After:           []License{after},
		AffectedAnswers: affectedRefsForSources([]string{src.ID}, s.answers),
		Alternatives:    mergeAlternatives(nil, src.AlternativeMaterials),
	}
	if !isUpdate {
		event.Before = []License{}
	}
	s.events = append(s.events, event)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	copiedLicense := after
	copiedLicense.Regions = append([]string(nil), after.Regions...)
	copiedLicense.Purposes = append([]string(nil), after.Purposes...)
	return s.mockResult([]LicenseEvent{event}, nil, &copiedLicense), nil
}

func (s *Service) ExpireSource(sourceID, actor string) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.sourceByID(strings.TrimSpace(sourceID))
	if !ok {
		return MockMutationResult{}, badRequest("source_not_found", "来源不存在")
	}
	now := s.nowTime()
	before := licensesForSource(s.catalog, src.ID)
	if len(before) == 0 {
		return MockMutationResult{}, conflict("no_license", "来源没有可过期的许可")
	}
	before = cloneLicenses(before)
	for i := range s.catalog.Licenses {
		if s.catalog.Licenses[i].SourceID != src.ID {
			continue
		}
		s.catalog.Licenses[i].ExpiresAt = now
		if s.catalog.Licenses[i].StartsAt.After(now) {
			s.catalog.Licenses[i].StartsAt = now.Add(-time.Second)
		}
		s.catalog.Licenses[i].UpdatedAt = now
		s.catalog.Licenses[i].Version++
	}
	if err := s.persistCatalog(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	after := cloneLicenses(licensesForSource(s.catalog, src.ID))
	event := LicenseEvent{
		EventID:         newID("evt_"),
		Kind:            "license_expired",
		At:              now,
		Actor:           actorOrDefault(actor),
		Reason:          "本地 mock 将许可立即置为过期",
		SourceIDs:       []string{src.ID},
		Before:          before,
		After:           after,
		AffectedAnswers: affectedRefsForSources([]string{src.ID}, s.answers),
		Alternatives:    mergeAlternatives(nil, src.AlternativeMaterials),
	}
	s.events = append(s.events, event)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	return s.mockResult([]LicenseEvent{event}, nil, nil), nil
}

func (s *Service) RestrictSource(req RestrictRequest) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.sourceByID(strings.TrimSpace(req.SourceID))
	if !ok {
		return MockMutationResult{}, badRequest("source_not_found", "来源不存在")
	}
	if len(req.Regions) == 0 && len(req.Purposes) == 0 {
		return MockMutationResult{}, badRequest("missing_scope", "regions 或 purposes 至少提供一项")
	}
	now := s.nowTime()
	before := cloneLicenses(licensesForSource(s.catalog, src.ID))
	if len(before) == 0 {
		return MockMutationResult{}, conflict("no_license", "来源没有可收紧的许可")
	}
	changed := 0
	for i := range s.catalog.Licenses {
		lic := &s.catalog.Licenses[i]
		if lic.SourceID != src.ID || isDeny(*lic) {
			continue
		}
		if len(req.Regions) > 0 {
			lic.Regions = uniqueStrings(req.Regions)
		}
		if len(req.Purposes) > 0 {
			lic.Purposes = uniqueStrings(req.Purposes)
		}
		lic.UpdatedAt = now
		lic.Version++
		changed++
	}
	if changed == 0 {
		return MockMutationResult{}, conflict("no_license", "来源没有允许型许可可收紧")
	}
	if err := s.persistCatalog(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	after := cloneLicenses(licensesForSource(s.catalog, src.ID))
	event := LicenseEvent{
		EventID:         newID("evt_"),
		Kind:            "license_restricted",
		At:              now,
		Actor:           actorOrDefault(req.Actor),
		Reason:          "本地 mock 收紧地区或用途范围",
		SourceIDs:       []string{src.ID},
		Before:          before,
		After:           after,
		AffectedAnswers: affectedRefsForSources([]string{src.ID}, s.answers),
		Alternatives:    mergeAlternatives(nil, src.AlternativeMaterials),
	}
	s.events = append(s.events, event)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	return s.mockResult([]LicenseEvent{event}, nil, nil), nil
}

func (s *Service) mockResult(events []LicenseEvent, conflict *LicenseConflict, license *License) MockMutationResult {
	now := s.nowTime()
	return MockMutationResult{
		Events:   append([]LicenseEvent(nil), events...),
		Conflict: conflict,
		License:  license,
		Now:      now,
		State: MockState{
			Now:             now,
			ClockOffsetSecs: int64(s.clockOffset.Seconds()),
			Revision:        s.catalog.Revision,
			SourceCount:     len(s.catalog.Sources),
			LicenseCount:    len(s.catalog.Licenses),
			AnswerCount:     len(s.answers),
			BatchCount:      len(s.batches),
			EventCount:      len(s.events),
		},
	}
}

func actorOrDefault(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "local-mock"
	}
	return actor
}

func affectedRefsForSources(sourceIDs []string, answers []Answer) []AnswerRef {
	set := make(map[string]struct{}, len(sourceIDs))
	for _, id := range sourceIDs {
		set[id] = struct{}{}
	}
	var refs []AnswerRef
	for _, answer := range answers {
		for _, cited := range answer.Sources {
			if _, ok := set[cited.SourceID]; !ok {
				continue
			}
			refs = append(refs, answerRef(answer))
			break
		}
	}
	return refs
}

func alternativesForSources(sources []Source) []Alternative {
	var result []Alternative
	for _, src := range sources {
		result = mergeAlternatives(result, src.AlternativeMaterials)
	}
	return result
}

func (s *Service) SimulateConflict(sourceID, actor string) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.sourceByID(strings.TrimSpace(sourceID))
	if !ok {
		return MockMutationResult{}, badRequest("source_not_found", "来源不存在")
	}
	if strings.TrimSpace(src.ContentKey) == "" {
		return MockMutationResult{}, badRequest("missing_content_key",
			"来源缺少 content_key，无法模拟同一内容的许可冲突")
	}
	now := s.nowTime()
	mirror, hasMirror := s.contradictingSibling(src)
	before := cloneLicenses(licensesForSource(s.catalog, src.ID))
	if hasMirror {
		before = append(before, licensesForSource(s.catalog, mirror.ID)...)
	}
	if !hasMirror {
		mirror = s.createMirrorSource(src)
	}
	if err := s.makeMirrorTermsDiffer(src, mirror); err != nil {
		return MockMutationResult{}, err
	}
	if err := s.persistCatalog(); err != nil {
		return MockMutationResult{}, internalError(err)
	}

	ctx := conflictContext(src, s.catalog)
	conflicts := crossSourceConflicts(src, s.catalog, ctx)
	var conflict *LicenseConflict
	if len(conflicts) > 0 {
		copied := conflicts[0]
		conflict = &copied
	} else {
		all := append(cloneLicenses(licensesForSource(s.catalog, src.ID)),
			licensesForSource(s.catalog, mirror.ID)...)
		manual := LicenseConflict{
			ContentKey: src.ContentKey,
			SourceIDs:  []string{src.ID, mirror.ID},
			LicenseIDs: licenseIDs(all),
			Reason:     "同一内容的来源许可条款不一致，来源并列保留",
			Licenses:   all,
		}
		conflict = &manual
	}
	after := append(cloneLicenses(licensesForSource(s.catalog, src.ID)),
		licensesForSource(s.catalog, mirror.ID)...)
	event := LicenseEvent{
		EventID: newID("evt_"),
		Kind:    "license_conflict",
		At:      now,
		Actor:   actorOrDefault(actor),
		Reason:  "本地 mock 创建同一内容的不同许可来源",
		SourceIDs: []string{
			src.ID, mirror.ID,
		},
		Before:          before,
		After:           after,
		AffectedAnswers: affectedRefsForSources([]string{src.ID, mirror.ID}, s.answers),
		Alternatives:    alternativesForSources([]Source{src, mirror}),
		Conflict:        conflict,
	}
	s.events = append(s.events, event)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	return s.mockResult([]LicenseEvent{event}, conflict, nil), nil
}

func (s *Service) contradictingSibling(src Source) (Source, bool) {
	for _, other := range s.catalog.Sources {
		if other.ID != src.ID && other.ContentKey == src.ContentKey {
			return other, true
		}
	}
	return Source{}, false
}

func (s *Service) createMirrorSource(src Source) Source {
	id := src.ID + "-mirror"
	for {
		if _, ok := s.sourceByID(id); !ok {
			break
		}
		id += "-x"
	}
	mirror := cloneSource(src)
	mirror.ID = id
	mirror.Title = src.Title + "（镜像）"
	mirror.Publisher = strings.TrimSpace(src.Publisher + " / mirror")
	index := s.sourceIndex(src.ID)
	s.catalog.Sources = append(s.catalog.Sources, Source{})
	copy(s.catalog.Sources[index+2:], s.catalog.Sources[index+1:])
	s.catalog.Sources[index+1] = mirror
	return mirror
}

func (s *Service) makeMirrorTermsDiffer(src, mirror Source) error {
	var target *License
	for i := range s.catalog.Licenses {
		lic := &s.catalog.Licenses[i]
		if lic.SourceID == mirror.ID && !isDeny(*lic) {
			target = lic
			break
		}
	}
	now := s.nowTime()
	if target == nil {
		sourceLicenses := licensesForSource(s.catalog, src.ID)
		if len(sourceLicenses) == 0 {
			return conflict("no_license", "来源没有可复制的许可")
		}
		base := sourceLicenses[0]
		base.ID = newID("lic_")
		base.SourceID = mirror.ID
		base.Version = 1
		base.StartsAt = now
		if base.ExpiresAt.IsZero() {
			base.ExpiresAt = now.Add(14 * 24 * time.Hour)
		} else {
			base.ExpiresAt = base.ExpiresAt.Add(7 * 24 * time.Hour)
		}
		base.UpdatedAt = now
		s.catalog.Licenses = append(s.catalog.Licenses, base)
		return nil
	}
	if target.ExpiresAt.IsZero() {
		target.ExpiresAt = now.Add(14 * 24 * time.Hour)
	} else {
		target.ExpiresAt = target.ExpiresAt.Add(7 * 24 * time.Hour)
	}
	target.UpdatedAt = now
	target.Version++
	return nil
}

func conflictContext(src Source, catalog Catalog) RequestContext {
	for _, lic := range licensesForSource(catalog, src.ID) {
		region := "global"
		purpose := "research"
		for _, value := range lic.Regions {
			if value != "*" {
				region = strings.ToLower(value)
				break
			}
		}
		for _, value := range lic.Purposes {
			if value != "*" {
				purpose = strings.ToLower(value)
				break
			}
		}
		return RequestContext{Region: region, Purpose: purpose}
	}
	return RequestContext{Region: "global", Purpose: "research"}
}

func (s *Service) sourceIndex(id string) int {
	for i, src := range s.catalog.Sources {
		if src.ID == id {
			return i
		}
	}
	return -1
}

func (s *Service) AdvanceClock(req ClockRequest) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	advance, err := time.ParseDuration(strings.TrimSpace(req.Advance))
	if err != nil || advance <= 0 {
		return MockMutationResult{}, badRequest("invalid_advance", "advance 必须是正的时间间隔，例如 48h")
	}
	if advance > 10*365*24*time.Hour {
		return MockMutationResult{}, badRequest("invalid_advance", "advance 不能超过 10 年")
	}
	oldNow := s.nowTime()
	s.clockOffset += advance
	newNow := s.nowTime()
	actor := actorOrDefault(req.Actor)

	type expiredGroup struct {
		source Source
		lics   []License
	}
	var groups []expiredGroup
	for _, src := range s.catalog.Sources {
		var changed []License
		for _, lic := range licensesForSource(s.catalog, src.ID) {
			if lic.ExpiresAt.IsZero() {
				continue
			}
			if lic.ExpiresAt.After(oldNow) && !lic.ExpiresAt.After(newNow) {
				changed = append(changed, lic)
			}
		}
		if len(changed) > 0 {
			groups = append(groups, expiredGroup{source: src, lics: changed})
		}
	}

	var events []LicenseEvent
	for _, group := range groups {
		all := cloneLicenses(licensesForSource(s.catalog, group.source.ID))
		events = append(events, LicenseEvent{
			EventID:         newID("evt_"),
			Kind:            "clock_expired",
			At:              newNow,
			Actor:           actor,
			Reason:          "本地 mock 时钟前进 " + advance.String(),
			SourceIDs:       []string{group.source.ID},
			Before:          all,
			After:           cloneLicenses(all),
			AffectedAnswers: affectedRefsForSources([]string{group.source.ID}, s.answers),
			Alternatives:    mergeAlternatives(nil, group.source.AlternativeMaterials),
		})
	}
	if len(events) == 0 {
		events = append(events, LicenseEvent{
			EventID:   newID("evt_"),
			Kind:      "clock_advance",
			At:        newNow,
			Actor:     actor,
			Reason:    "本地 mock 时钟前进 " + advance.String() + "，没有新增过期来源",
			SourceIDs: []string{},
		})
	}
	s.events = append(s.events, events...)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	return s.mockResult(events, nil, nil), nil
}

func (s *Service) ResetCatalog(actor string) (MockMutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowTime()
	oldSources := append([]Source(nil), s.catalog.Sources...)
	before := cloneLicenses(s.catalog.Licenses)
	seed := seedCatalog(now)
	seed.Revision = s.catalog.Revision + 1
	seed.UpdatedAt = now
	s.catalog = seed
	if err := s.store.save(catalogFile, s.catalog); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	after := cloneLicenses(s.catalog.Licenses)
	ids := make([]string, 0, len(oldSources)+len(s.catalog.Sources))
	for _, src := range oldSources {
		ids = append(ids, src.ID)
	}
	for _, src := range s.catalog.Sources {
		ids = append(ids, src.ID)
	}
	ids = uniqueStrings(ids)
	allRefs := make([]AnswerRef, 0, len(s.answers))
	for _, answer := range s.answers {
		allRefs = append(allRefs, answerRef(answer))
	}
	event := LicenseEvent{
		EventID:         newID("evt_"),
		Kind:            "catalog_reset",
		At:              now,
		Actor:           actorOrDefault(actor),
		Reason:          "本地 mock 重置为初始许可目录，历史答案与批次保留",
		SourceIDs:       ids,
		Before:          before,
		After:           after,
		AffectedAnswers: allRefs,
		Alternatives:    alternativesForSources(s.catalog.Sources),
	}
	s.events = append(s.events, event)
	if err := s.persistEvents(); err != nil {
		return MockMutationResult{}, internalError(err)
	}
	return s.mockResult([]LicenseEvent{event}, nil, nil), nil
}
