package service

import (
	"errors"

	"localesvc/internal/locale"
	"localesvc/internal/store"
)

// Revise 保存人工修订：旧值作为历史版本原样保留，新版本标记 manual 例外。
func (s *Service) Revise(id, localized, reason string) (FieldResult, error) {
	entry, ok := s.store.Get(id)
	if !ok {
		return FieldResult{}, errors.New("entry not found: " + id)
	}
	latest := entry.CurrentVersion()
	if reason == "" {
		reason = "manual-revision"
	}
	entry = s.store.AppendVersion(id, entry.Locale, entry.Kind, store.Version{
		Raw:         latest.Raw,
		Localized:   localized,
		MatchedRule: latest.MatchedRule,
		Manual:      true,
		Reason:      reason,
	})
	return resultOf(entry, entry.CurrentVersion(), false), nil
}

// RecomputeScope 限定重算影响面：按标签与字段类型缩小范围，空值表示不过滤。
type RecomputeScope struct {
	Locales []string // 受影响标签，例如 ["de-DE"]；空表示全部
	Kinds   []string // 受影响字段类型，例如 ["currency","number"]；空表示全部
	Reason  string
}

// RecomputeReport 汇总一次选择性重算的处理结果。
type RecomputeReport struct {
	Recomputed    []FieldResult `json:"recomputed"`
	SkippedManual []string      `json:"skippedManual"`
	Unchanged     []string      `json:"unchanged"`
}

// Recompute 仅重算落在 scope 内且当前不是人工修订的条目。
// 输出与现有本地化结果一致时不产生新版本，避免噪声历史。
func (s *Service) Recompute(scope RecomputeScope) (RecomputeReport, error) {
	report := RecomputeReport{}
	localeSet := toSet(scope.Locales)
	kindSet := toSet(scope.Kinds)

	for _, entry := range s.store.All() {
		if len(localeSet) > 0 && !localeSet[entry.Locale] {
			continue
		}
		if len(kindSet) > 0 && !kindSet[entry.Kind] {
			continue
		}
		if entry.IsManualCurrent() {
			report.SkippedManual = append(report.SkippedManual, entry.ID)
			continue
		}

		latest := entry.CurrentVersion()
		tag, err := parseEntryLocale(entry.Locale)
		if err != nil {
			return report, err
		}
		localized, matched, err := s.engine.Format(tag, locale.Kind(entry.Kind), latest.Raw)
		if err != nil {
			return report, err
		}
		if localized == latest.Localized && matched == latest.MatchedRule {
			report.Unchanged = append(report.Unchanged, entry.ID)
			continue
		}
		reason := scope.Reason
		if reason == "" {
			reason = "rule-change-recompute"
		}
		updated := s.store.AppendVersion(entry.ID, entry.Locale, entry.Kind, store.Version{
			Raw:         latest.Raw,
			Localized:   localized,
			MatchedRule: matched,
			Manual:      false,
			Reason:      reason,
		})
		report.Recomputed = append(report.Recomputed, resultOf(updated, updated.CurrentVersion(), false))
	}
	return report, nil
}

func toSet(items []string) map[string]bool {
	set := map[string]bool{}
	for _, item := range items {
		set[item] = true
	}
	return set
}
