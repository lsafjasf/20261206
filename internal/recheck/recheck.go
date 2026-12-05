// Package recheck determines which applicable pages must be re-verified after
// a component version switch. Page bindings use exact component ids, so
// switching one component never pulls in pages bound to a similar component.
package recheck

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"designspec/internal/domain"
	"designspec/internal/retrieve"
)

// RecheckItem is one concrete verification action for a page.
type RecheckItem struct {
	RuleKey          string `json:"rule_key"`
	RuleName         string `json:"rule_name"`
	Platform         string `json:"platform"`
	PlatformLabel    string `json:"platform_label"`
	ChangeType       string `json:"change_type"`
	CheckInstruction string `json:"check_instruction"`
	OldSummary       string `json:"old_summary,omitempty"`
	NewSummary       string `json:"new_summary,omitempty"`
	EvidenceOld      string `json:"evidence_old,omitempty"`
	EvidenceNew      string `json:"evidence_new,omitempty"`
}

// PageRecheck is the per-page recheck outcome.
type PageRecheck struct {
	PageID            string                `json:"page_id"`
	PageName          string                `json:"page_name"`
	Path              string                `json:"path"`
	Platforms         []string              `json:"platforms"`
	ComponentID       string                `json:"component_id"`
	BoundVersion      string                `json:"bound_version"`
	TargetVersion     string                `json:"target_version"`
	Status            string                `json:"status"` // recheck_required | already_on_target | other_version
	AffectedRuleCount int                   `json:"affected_rule_count"`
	Changes           []retrieve.RuleChange `json:"changes"`
	RecheckItems      []RecheckItem         `json:"recheck_items"`
}

// Summary counts pages and checklist items.
type Summary struct {
	PagesScanned     int `json:"pages_scanned"`
	PagesWithBinding int `json:"pages_with_binding"`
	RecheckRequired  int `json:"recheck_required"`
	AlreadyOnTarget  int `json:"already_on_target"`
	OtherVersion     int `json:"other_version"`
	TotalCheckItems  int `json:"total_check_items"`
}

// Report is the version-switch recheck output.
type Report struct {
	ComponentID   string        `json:"component_id"`
	ComponentName string        `json:"component_name"`
	FromVersion   string        `json:"from_version"`
	ToVersion     string        `json:"to_version"`
	AsOf          string        `json:"as_of"`
	Pages         []PageRecheck `json:"pages"`
	Summary       Summary       `json:"summary"`
	Notes         []string      `json:"notes"`
}

// Build runs the switch analysis for one exact component and version pair.
func Build(d *domain.Dataset, svc *retrieve.Service, componentID, from, to string, asOf time.Time) (*Report, error) {
	changes, err := svc.DiffVersions(componentID, from, to)
	if err != nil {
		return nil, err
	}

	var compMeta *domain.Component
	for i := range d.Components {
		if d.Components[i].ComponentID == componentID {
			compMeta = &d.Components[i]
		}
	}

	rep := &Report{
		ComponentID: componentID, FromVersion: from, ToVersion: to,
		AsOf: asOf.Format(domain.DateLayout), Pages: []PageRecheck{}, Notes: []string{},
	}
	if compMeta != nil {
		rep.ComponentName = compMeta.Name
		if len(compMeta.SimilarTo) > 0 {
			rep.Notes = append(rep.Notes, fmt.Sprintf(
				"相似组件 %s 与 %s 不共用规则；%s 从 %s 切换到 %s 后，仅精确绑定旧版本 %s@%s 的页面进入重新核对范围",
				strings.Join(compMeta.SimilarTo, "、"), componentID, componentID, from, to, componentID, from))
		}
	}
	rep.Notes = append(rep.Notes, "组件版本切换后，所有仍绑定旧版本的适用页面必须重新核对规则差异并留痕。")

	for _, page := range d.Pages {
		rep.Summary.PagesScanned++
		binding := findBinding(page.Bindings, componentID)
		if binding == nil {
			continue
		}
		rep.Summary.PagesWithBinding++
		pr := PageRecheck{
			PageID: page.PageID, PageName: page.Name, Path: page.Path,
			Platforms:   append([]string(nil), page.Platforms...),
			ComponentID: componentID, BoundVersion: binding.Version, TargetVersion: to,
			Changes: []retrieve.RuleChange{}, RecheckItems: []RecheckItem{},
		}
		switch binding.Version {
		case from:
			pr.Status = "recheck_required"
			rep.Summary.RecheckRequired++
		case to:
			pr.Status = "already_on_target"
			rep.Summary.AlreadyOnTarget++
		default:
			pr.Status = "other_version"
			rep.Summary.OtherVersion++
		}

		if pr.Status == "recheck_required" {
			for _, ch := range changes {
				if !platformIntersects(ch.Platform, page.Platforms) {
					continue
				}
				pr.Changes = append(pr.Changes, ch)
				pr.RecheckItems = append(pr.RecheckItems, NewRecheckItem(page.Name, to, ch))
			}
			pr.AffectedRuleCount = len(pr.Changes)
			rep.Summary.TotalCheckItems += len(pr.RecheckItems)
		}
		rep.Pages = append(rep.Pages, pr)
	}

	sort.SliceStable(rep.Pages, func(i, j int) bool {
		rank := map[string]int{"recheck_required": 0, "other_version": 1, "already_on_target": 2}
		if rank[rep.Pages[i].Status] != rank[rep.Pages[j].Status] {
			return rank[rep.Pages[i].Status] < rank[rep.Pages[j].Status]
		}
		return rep.Pages[i].PageID < rep.Pages[j].PageID
	})
	return rep, nil
}

func findBinding(bindings []domain.PageBinding, componentID string) *domain.PageBinding {
	for i := range bindings {
		if bindings[i].ComponentID == componentID {
			return &bindings[i]
		}
	}
	return nil
}

func platformIntersects(slotPlatform string, pagePlatforms []string) bool {
	for _, p := range pagePlatforms {
		if p == slotPlatform || slotPlatform == "all" {
			return true
		}
	}
	return false
}

// NewRecheckItem converts a rule change into an actionable checklist item.
func NewRecheckItem(pageName, toVersion string, ch retrieve.RuleChange) RecheckItem {
	item := RecheckItem{
		RuleKey: ch.RuleKey, RuleName: ch.RuleName, Platform: ch.Platform,
		PlatformLabel: PlatformLabel(ch.Platform), ChangeType: ch.ChangeType,
	}
	if ch.Old != nil {
		item.OldSummary = FormatValues(ch.Old.Values)
		item.EvidenceOld = ch.Old.EvidenceID
	}
	if ch.New != nil {
		item.NewSummary = FormatValues(ch.New.Values)
		item.EvidenceNew = ch.New.EvidenceID
	}
	switch ch.ChangeType {
	case "value_changed":
		item.CheckInstruction = fmt.Sprintf(
			"核对「%s」%s规则「%s」是否已按 %s 新规范落地：新值 %s；旧值（%s）已失效，需更新实现与视觉走查。",
			pageName, item.PlatformLabel, ch.RuleName, toVersion, item.NewSummary, item.OldSummary)
	case "added":
		item.CheckInstruction = fmt.Sprintf(
			"「%s」需新增落实 %s规则「%s」（%s），并在设计稿与页面中完成验收。",
			pageName, item.PlatformLabel, ch.RuleName, item.NewSummary)
	case "removed":
		item.CheckInstruction = fmt.Sprintf(
			"「%s」确认 %s规则「%s」在 %s 中已移除：%s；清理页面中对旧约束的依赖。",
			pageName, item.PlatformLabel, ch.RuleName, toVersion, item.OldSummary)
	}
	return item
}

// PlatformLabel maps platform ids to Chinese labels.
func PlatformLabel(p string) string {
	switch p {
	case domain.PlatformMobile:
		return "移动端"
	case domain.PlatformDesktop:
		return "桌面端"
	case "all":
		return "全平台"
	default:
		return p
	}
}

// FormatValues renders structured rule values as stable "k=v" pairs.
func FormatValues(values map[string]any) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, values[k]))
	}
	return strings.Join(parts, ", ")
}
