package knowledge

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func normalizeContext(ctx RequestContext) RequestContext {
	region := strings.ToLower(strings.TrimSpace(ctx.Region))
	if region == "" {
		region = "global"
	}
	purpose := strings.ToLower(strings.TrimSpace(ctx.Purpose))
	if purpose == "" {
		purpose = "research"
	}
	return RequestContext{Region: region, Purpose: purpose}
}

func scopeMatches(lic License, ctx RequestContext) bool {
	return matchesRegion(lic.Regions, ctx.Region) && matchesPurpose(lic.Purposes, ctx.Purpose)
}

func matchesRegion(regions []string, region string) bool {
	for _, candidate := range regions {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "*" || candidate == region {
			return true
		}
	}
	return false
}

func matchesPurpose(purposes []string, purpose string) bool {
	for _, candidate := range purposes {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "*" || candidate == purpose {
			return true
		}
	}
	return false
}

func isDeny(lic License) bool {
	return strings.ToLower(strings.TrimSpace(lic.Effect)) == EffectDeny
}

func clauseActive(lic License, now time.Time) bool {
	if !lic.StartsAt.IsZero() && now.Before(lic.StartsAt) {
		return false
	}
	return lic.ExpiresAt.IsZero() || now.Before(lic.ExpiresAt)
}

func clausePending(lic License, now time.Time) bool {
	return !lic.StartsAt.IsZero() && now.Before(lic.StartsAt)
}

func clauseExpired(lic License, now time.Time) bool {
	return !lic.ExpiresAt.IsZero() && !now.Before(lic.ExpiresAt)
}

func licensesForSource(catalog Catalog, sourceID string) []License {
	var result []License
	for _, lic := range catalog.Licenses {
		if lic.SourceID == sourceID {
			result = append(result, lic)
		}
	}
	return result
}

func evaluateSource(src Source, catalog Catalog, rawCtx RequestContext, now time.Time, window time.Duration, answers []Answer) SourceStatus {
	ctx := normalizeContext(rawCtx)
	all := licensesForSource(catalog, src.ID)
	var matching []License
	for _, lic := range all {
		if scopeMatches(lic, ctx) {
			matching = append(matching, lic)
		}
	}

	status := SourceStatus{
		Source:             src,
		Region:             ctx.Region,
		Purpose:            ctx.Purpose,
		ApplicableLicenses: cloneLicenses(matching),
		AllLicenses:        cloneLicenses(all),
		Alternatives:       cloneAlternatives(src.AlternativeMaterials),
		Conflicts:          crossSourceConflicts(src, catalog, ctx),
		AffectedAnswers:    affectedAnswerRefs(src.ID, answers),
	}

	var activeAllow, activeDeny []License
	for _, lic := range matching {
		if !clauseActive(lic, now) {
			continue
		}
		if isDeny(lic) {
			activeDeny = append(activeDeny, lic)
		} else {
			activeAllow = append(activeAllow, lic)
		}
	}

	switch {
	case len(activeAllow) > 0 && len(activeDeny) > 0:
		status.State = StateConflict
		status.Allowed = false
		ids := append(licenseIDs(activeAllow), licenseIDs(activeDeny)...)
		status.Warnings = append(status.Warnings, Warning{
			Code:       WarningConflict,
			Severity:   "critical",
			SourceID:   src.ID,
			Region:     ctx.Region,
			Purpose:    ctx.Purpose,
			Message:    "同一来源存在互相冲突的允许/禁止条款，冲突条款与来源均并列保留，自动生成已阻止",
			LicenseIDs: ids,
		})
	case len(activeDeny) > 0:
		status.State = StateRestricted
		status.Allowed = false
		status.Warnings = append(status.Warnings, Warning{
			Code:       WarningRestricted,
			Severity:   "critical",
			SourceID:   src.ID,
			Region:     ctx.Region,
			Purpose:    ctx.Purpose,
			Message:    "当前地区/用途被许可条款明确禁止",
			LicenseIDs: licenseIDs(activeDeny),
		})
	case len(activeAllow) > 0:
		status.Allowed = true
		expiry, seconds := nearestExpiry(activeAllow, now)
		status.ExpiresAt = expiry
		status.SecondsToExpiry = seconds
		status.State = StateActive
		if expiry != nil && expiry.Sub(now) <= window {
			status.State = StateExpiring
			status.Expiring = true
			status.Warnings = append(status.Warnings, Warning{
				Code:            WarningExpiring,
				Severity:        "warning",
				SourceID:        src.ID,
				Region:          ctx.Region,
				Purpose:         ctx.Purpose,
				Message:         fmt.Sprintf("许可将在 %s 到期，请提前确认替代资料", humanDuration(expiry.Sub(now))),
				ExpiresAt:       expiry,
				SecondsToExpiry: seconds,
				LicenseIDs:      licenseIDs(activeAllow),
			})
		}
	case len(matching) == 0:
		if len(all) == 0 {
			status.State = StateUnlicensed
			status.Warnings = append(status.Warnings, Warning{
				Code:     WarningUnlicensed,
				Severity: "critical",
				SourceID: src.ID,
				Region:   ctx.Region,
				Purpose:  ctx.Purpose,
				Message:  "来源没有可用的使用许可",
			})
		} else {
			status.State = StateRestricted
			status.Warnings = append(status.Warnings, Warning{
				Code:       WarningRestricted,
				Severity:   "critical",
				SourceID:   src.ID,
				Region:     ctx.Region,
				Purpose:    ctx.Purpose,
				Message:    scopeRestrictionMessage(all, ctx),
				LicenseIDs: licenseIDs(all),
			})
		}
	default:
		status.State = StateExpired
		if anyPending(matching, now) {
			status.State = StatePending
		}
		expiry, _ := latestExpiry(matching, now)
		status.ExpiresAt = expiry
		code := WarningExpired
		severity := "critical"
		message := "许可已过期，新的生成请求将被阻止；历史内容保持审计标识"
		if status.State == StatePending {
			code = WarningPending
			severity = "info"
			message = "许可尚未生效"
		}
		status.Warnings = append(status.Warnings, Warning{
			Code:       code,
			Severity:   severity,
			SourceID:   src.ID,
			Region:     ctx.Region,
			Purpose:    ctx.Purpose,
			Message:    message,
			ExpiresAt:  expiry,
			LicenseIDs: licenseIDs(matching),
		})
	}

	if len(status.Conflicts) > 0 {
		var conflictLicenses []License
		for _, conflict := range status.Conflicts {
			conflictLicenses = append(conflictLicenses, conflict.Licenses...)
		}
		status.Warnings = append(status.Warnings, Warning{
			Code:       WarningConflict,
			Severity:   "warning",
			SourceID:   src.ID,
			Region:     ctx.Region,
			Purpose:    ctx.Purpose,
			Message:    "同一内容的多个来源带有不同许可条款，来源与条款已并列保留",
			LicenseIDs: licenseIDs(conflictLicenses),
		})
	}

	return status
}

func evaluateAll(catalog Catalog, rawCtx RequestContext, now time.Time, window time.Duration, answers []Answer) []SourceStatus {
	statuses := make([]SourceStatus, 0, len(catalog.Sources))
	for _, src := range catalog.Sources {
		statuses = append(statuses, evaluateSource(src, catalog, rawCtx, now, window, answers))
	}
	return statuses
}

func buildWarningReport(catalog Catalog, rawCtx RequestContext, now time.Time, window time.Duration, answers []Answer) WarningReport {
	ctx := normalizeContext(rawCtx)
	statuses := evaluateAll(catalog, ctx, now, window, answers)
	report := WarningReport{
		GeneratedAt: now.UTC(),
		Region:      ctx.Region,
		Purpose:     ctx.Purpose,
		WindowHours: window.Hours(),
	}
	for _, status := range statuses {
		if len(status.Warnings) == 0 {
			continue
		}
		report.Warnings = append(report.Warnings, status.Warnings...)
		report.Groups = append(report.Groups, WarningGroup{
			SourceID:     status.Source.ID,
			SourceTitle:  status.Source.Title,
			Region:       status.Region,
			Purpose:      status.Purpose,
			State:        status.State,
			Warnings:     status.Warnings,
			Alternatives: status.Alternatives,
		})
	}
	return report
}

func crossSourceConflicts(src Source, catalog Catalog, ctx RequestContext) []LicenseConflict {
	if strings.TrimSpace(src.ContentKey) == "" {
		return nil
	}
	var conflicts []LicenseConflict
	for _, other := range catalog.Sources {
		if other.ID == src.ID || other.ContentKey != src.ContentKey {
			continue
		}
		left := matchingOrAllLicenses(catalog, src.ID, ctx)
		right := matchingOrAllLicenses(catalog, other.ID, ctx)
		if licenseFingerprint(left) == licenseFingerprint(right) {
			continue
		}
		all := append(cloneLicenses(left), right...)
		conflicts = append(conflicts, LicenseConflict{
			ContentKey: src.ContentKey,
			SourceIDs:  []string{src.ID, other.ID},
			LicenseIDs: licenseIDs(all),
			Reason: fmt.Sprintf("来源 %s 与 %s 指向同一内容，但许可条款不同；两者并列保留，不做覆盖",
				src.ID, other.ID),
			Licenses: all,
		})
	}
	return conflicts
}

func matchingOrAllLicenses(catalog Catalog, sourceID string, ctx RequestContext) []License {
	all := licensesForSource(catalog, sourceID)
	var matching []License
	for _, lic := range all {
		if scopeMatches(lic, ctx) {
			matching = append(matching, lic)
		}
	}
	if len(matching) > 0 {
		return matching
	}
	return all
}

func licenseFingerprint(licenses []License) string {
	parts := make([]string, 0, len(licenses))
	for _, lic := range licenses {
		effect := EffectAllow
		if isDeny(lic) {
			effect = EffectDeny
		}
		regions := append([]string(nil), lic.Regions...)
		purposes := append([]string(nil), lic.Purposes...)
		sort.Strings(regions)
		sort.Strings(purposes)
		parts = append(parts, fmt.Sprintf("%s|%s|%s|%s|%s",
			effect,
			strings.Join(regions, ","),
			strings.Join(purposes, ","),
			lic.StartsAt.UTC().Format(time.RFC3339),
			lic.ExpiresAt.UTC().Format(time.RFC3339),
		))
	}
	sort.Strings(parts)
	return strings.Join(parts, "&&")
}

func nearestExpiry(licenses []License, now time.Time) (*time.Time, int64) {
	var nearest *time.Time
	var seconds int64
	for _, lic := range licenses {
		if lic.ExpiresAt.IsZero() {
			continue
		}
		expiry := lic.ExpiresAt.UTC()
		if nearest == nil || expiry.Before(*nearest) {
			copied := expiry
			nearest = &copied
			seconds = int64(expiry.Sub(now).Seconds())
		}
	}
	return nearest, seconds
}

func latestExpiry(licenses []License, now time.Time) (*time.Time, int64) {
	var latest *time.Time
	var seconds int64
	for _, lic := range licenses {
		if lic.ExpiresAt.IsZero() {
			continue
		}
		expiry := lic.ExpiresAt.UTC()
		if latest == nil || expiry.After(*latest) {
			copied := expiry
			latest = &copied
			seconds = int64(expiry.Sub(now).Seconds())
		}
	}
	return latest, seconds
}

func anyPending(licenses []License, now time.Time) bool {
	for _, lic := range licenses {
		if clausePending(lic, now) {
			return true
		}
	}
	return false
}

func scopeRestrictionMessage(licenses []License, ctx RequestContext) string {
	var regions, purposes []string
	for _, lic := range licenses {
		regions = append(regions, lic.Regions...)
		purposes = append(purposes, lic.Purposes...)
	}
	return fmt.Sprintf("许可不允许地区 %q 或用途 %q；已登记地区 %s，用途 %s",
		ctx.Region, ctx.Purpose,
		strings.Join(uniqueStrings(regions), ","),
		strings.Join(uniqueStrings(purposes), ","))
}

func licenseIDs(licenses []License) []string {
	ids := make([]string, 0, len(licenses))
	seen := make(map[string]struct{}, len(licenses))
	for _, lic := range licenses {
		if _, ok := seen[lic.ID]; ok {
			continue
		}
		seen[lic.ID] = struct{}{}
		ids = append(ids, lic.ID)
	}
	return ids
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func cloneLicenses(licenses []License) []License {
	result := make([]License, len(licenses))
	copy(result, licenses)
	for i := range result {
		result[i].Regions = append([]string(nil), result[i].Regions...)
		result[i].Purposes = append([]string(nil), result[i].Purposes...)
	}
	return result
}

func cloneAlternatives(input []Alternative) []Alternative {
	result := make([]Alternative, len(input))
	copy(result, input)
	return result
}

func affectedAnswerRefs(sourceID string, answers []Answer) []AnswerRef {
	var refs []AnswerRef
	for _, answer := range answers {
		for _, cited := range answer.Sources {
			if cited.SourceID != sourceID {
				continue
			}
			refs = append(refs, answerRef(answer))
			break
		}
	}
	return refs
}

func answerRef(answer Answer) AnswerRef {
	sourceIDs := make([]string, 0, len(answer.Sources))
	for _, cited := range answer.Sources {
		sourceIDs = append(sourceIDs, cited.SourceID)
	}
	return AnswerRef{
		AuditID:   answer.AuditID,
		RequestID: answer.RequestID,
		BatchID:   answer.BatchID,
		Question:  answer.Query,
		Region:    answer.Region,
		Purpose:   answer.Purpose,
		CreatedAt: answer.CreatedAt,
		SourceIDs: sourceIDs,
	}
}

func blockReasons(status SourceStatus) []string {
	var reasons []string
	for _, warning := range status.Warnings {
		reasons = append(reasons, warning.Message)
	}
	if len(reasons) == 0 {
		reasons = []string{"许可状态不允许新的生成请求"}
	}
	return reasons
}

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d >= 24*time.Hour {
		return fmt.Sprintf("%.1f 天", d.Hours()/24)
	}
	if d >= time.Hour {
		return fmt.Sprintf("%.1f 小时", d.Hours())
	}
	return fmt.Sprintf("%d 分钟", int(d.Minutes()))
}
