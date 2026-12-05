package mockgen

import "designspec/internal/domain"

// Source document ids and paths for the local mock design system.
const (
	DocButton     = "ds-button-v4"
	DocIconButton = "ds-icon-button-v2"
	DocSwitch     = "ds-switch-v3"
	DocTabs       = "ds-tabs-v2"
	DocNavigation = "ds-navigation-v1"
)

func source(docID, path, section, anchor string) domain.Source {
	return domain.Source{
		DocID: docID, Path: path, Section: section,
		URL: "https://design.example.com/" + path + "#" + anchor,
	}
}

// buildEvidence returns the full dated evidence corpus. Dates form explicit
// release/expiration chains so retrieval can demonstrate supersession,
// release-date filtering and platform scope.
func buildEvidence() []domain.Evidence {
	btnDoc := "docs/components/button.md"

	return []domain.Evidence{
		// ---- Button 1.0.0 (fully superseded by 1.4.0) ----
		{
			EvidenceID: "EV-BTN-1001", ComponentID: "button", Version: "1.0.0",
			ReleasedAt: "2024-03-01", EffectiveFrom: "2024-03-01", ExpiresAt: "2025-09-01",
			SupersededBy: "EV-BTN-1401", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "touch-target-size", RuleName: "触控区域尺寸", Category: "interaction",
			Excerpt:    "Button 1.0.0：移动端按钮最小触控区域为 40×40dp。该尺寸低于无障碍推荐的 44dp，仅适用于 2025-09 之前归档的旧设计稿。",
			Values:     map[string]any{"min_tap_target_dp": 40},
			ChangeNote: "1.4.0 将最小触控区域提升至 44dp。",
			Source:     source(DocButton, btnDoc, "尺寸 / 触控（1.0 归档）", "touch-target-1"),
		},
		// ---- Button 1.4.0 (superseded by 2.0.0 on 2026-01-15) ----
		{
			EvidenceID: "EV-BTN-1401", ComponentID: "button", Version: "1.4.0",
			ReleasedAt: "2025-09-01", EffectiveFrom: "2025-09-01", ExpiresAt: "2026-01-15",
			SupersededBy: "EV-BTN-2001", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "touch-target-size", RuleName: "触控区域尺寸", Category: "interaction",
			Excerpt:    "Button 1.4.0：移动端主按钮最小触控区域 44×44dp，按钮高度 44dp，水平内边距 16dp，字号 16sp。",
			Values:     map[string]any{"min_tap_target_dp": 44, "height_dp": 44, "padding_h_dp": 16, "font_size_sp": 16},
			ChangeNote: "2.0.0 将触控区域提升到 48dp，并调整主按钮通栏策略。",
			Source:     source(DocButton, btnDoc, "尺寸 / 触控（1.4）", "touch-target-14"),
		},
		{
			EvidenceID: "EV-BTN-1402", ComponentID: "button", Version: "1.4.0",
			ReleasedAt: "2025-09-01", EffectiveFrom: "2025-09-01", ExpiresAt: "2026-01-15",
			SupersededBy: "EV-BTN-2002", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "control-height", RuleName: "桌面控件高度", Category: "layout",
			Excerpt:    "Button 1.4.0：桌面端按钮高度 32px，水平内边距 12px，字号 14px，最小宽度 72px。",
			Values:     map[string]any{"height_px": 32, "padding_h_px": 12, "font_size_px": 14, "min_width_px": 72},
			ChangeNote: "2.0.0 桌面高度上调至 36px，最小宽度 88px。",
			Source:     source(DocButton, btnDoc, "尺寸 / 桌面（1.4）", "desktop-size-14"),
		},
		{
			EvidenceID: "EV-BTN-1403", ComponentID: "button", Version: "1.4.0",
			ReleasedAt: "2025-09-01", EffectiveFrom: "2025-09-01", ExpiresAt: "2026-01-15",
			SupersededBy: "EV-BTN-2004", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "corner-radius", RuleName: "圆角", Category: "visual",
			Excerpt:    "Button 1.4.0：移动端按钮圆角 8dp。",
			Values:     map[string]any{"radius_dp": 8},
			ChangeNote: "2.0.0 移动端圆角调整为 12dp。",
			Source:     source(DocButton, btnDoc, "圆角（1.4）", "radius-14-mobile"),
		},
		{
			EvidenceID: "EV-BTN-1404", ComponentID: "button", Version: "1.4.0",
			ReleasedAt: "2025-09-01", EffectiveFrom: "2025-09-01", ExpiresAt: "2026-01-15",
			SupersededBy: "EV-BTN-2005", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "corner-radius", RuleName: "圆角", Category: "visual",
			Excerpt:    "Button 1.4.0：桌面端按钮圆角 6px。",
			Values:     map[string]any{"radius_px": 6},
			ChangeNote: "2.0.0 桌面圆角调整为 8px。",
			Source:     source(DocButton, btnDoc, "圆角（1.4）", "radius-14-desktop"),
		},
		{
			EvidenceID: "EV-BTN-1405", ComponentID: "button", Version: "1.4.0",
			ReleasedAt: "2025-09-01", EffectiveFrom: "2025-09-01", ExpiresAt: "2026-01-15",
			SupersededBy: "EV-BTN-2003", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "contrast-ratio", RuleName: "文字对比度", Category: "accessibility",
			Excerpt: "按钮文字与背景对比度不低于 4.5:1（WCAG AA）。",
			Values:  map[string]any{"min_contrast_ratio": 4.5},
			Source:  source(DocButton, btnDoc, "无障碍 / 对比度", "contrast"),
		},
		// ---- Button 2.0.0 (current) ----
		{
			EvidenceID: "EV-BTN-2001", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "touch-target-size", RuleName: "触控区域尺寸", Category: "interaction",
			Excerpt: "Button 2.0.0：移动端按钮最小触控区域 48×48dp，高度 48dp，水平内边距 24dp，字号 16sp、字重 600。",
			Values:  map[string]any{"min_tap_target_dp": 48, "height_dp": 48, "padding_h_dp": 24, "font_size_sp": 16, "font_weight": 600},
			Source:  source(DocButton, btnDoc, "尺寸 / 触控（2.0）", "touch-target-2"),
		},
		{
			EvidenceID: "EV-BTN-2002", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "control-height", RuleName: "桌面控件高度", Category: "layout",
			Excerpt: "Button 2.0.0：桌面端按钮高度 36px，水平内边距 16px，字号 14px，最小宽度 88px。",
			Values:  map[string]any{"height_px": 36, "padding_h_px": 16, "font_size_px": 14, "min_width_px": 88},
			Source:  source(DocButton, btnDoc, "尺寸 / 桌面（2.0）", "desktop-size-2"),
		},
		{
			EvidenceID: "EV-BTN-2003", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "contrast-ratio", RuleName: "文字对比度", Category: "accessibility",
			Excerpt: "按钮文字与背景对比度不低于 4.5:1（WCAG AA）。",
			Values:  map[string]any{"min_contrast_ratio": 4.5},
			Source:  source(DocButton, btnDoc, "无障碍 / 对比度", "contrast"),
		},
		{
			EvidenceID: "EV-BTN-2004", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "corner-radius", RuleName: "圆角", Category: "visual",
			Excerpt: "Button 2.0.0：移动端按钮圆角 12dp；主按钮在窄屏可使用全宽通栏形态。",
			Values:  map[string]any{"radius_dp": 12},
			Source:  source(DocButton, btnDoc, "圆角（2.0）移动", "radius-2-mobile"),
		},
		{
			EvidenceID: "EV-BTN-2005", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "corner-radius", RuleName: "圆角", Category: "visual",
			Excerpt: "Button 2.0.0：桌面端按钮圆角 8px。",
			Values:  map[string]any{"radius_px": 8},
			Source:  source(DocButton, btnDoc, "圆角（2.0）桌面", "radius-2-desktop"),
		},
		{
			EvidenceID: "EV-BTN-2006", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"page-checkout-mobile"},
			RuleKey: "checkout-cta-layout", RuleName: "结算主按钮布局", Category: "layout",
			Excerpt: "Button 2.0.0 适用页面 page-checkout-mobile：结算主 CTA 在移动端吸底通栏，高度 56dp，底部安全区留白不小于 16dp。",
			Values:  map[string]any{"sticky_bottom": true, "full_width": true, "height_dp": 56, "safe_bottom_dp": 16},
			Source:  source(DocButton, btnDoc, "场景 / 结算页 CTA", "checkout-cta"),
		},
		{
			EvidenceID: "EV-BTN-2007", ComponentID: "button", Version: "2.0.0",
			ReleasedAt: "2026-01-15", EffectiveFrom: "2026-01-15", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "disabled-state", RuleName: "禁用态", Category: "interaction",
			Excerpt: "Button 2.0.0：禁用态透明度 0.4，鼠标光标为 not-allowed，且不响应任何点击与键盘激活。",
			Values:  map[string]any{"disabled_opacity": 0.4, "disabled_cursor": "not-allowed"},
			Source:  source(DocButton, btnDoc, "状态 / 禁用", "disabled"),
		},
		// ---- Button 2.1.0 future preview (filtered by date at 2026-12-06) ----
		{
			EvidenceID: "EV-BTN-2101", ComponentID: "button", Version: "2.1.0",
			ReleasedAt: "2027-06-01", EffectiveFrom: "2027-06-01", Status: domain.StatusDraft,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "loading-state", RuleName: "加载态", Category: "interaction",
			Excerpt: "Button 2.1.0（预览）：加载态按钮内置 20dp 指示器并保留文案，请求进行中禁止重复触发。",
			Values:  map[string]any{"spinner_size_dp": 20, "show_label": true},
			Source:  source(DocButton, btnDoc, "预览 / 加载态", "loading-preview"),
		},
	}
}
