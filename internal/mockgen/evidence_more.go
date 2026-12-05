package mockgen

import "designspec/internal/domain"

// buildMoreEvidence returns evidence for the other mock components. The
// icon-button corpus is intentionally separate from button even though the
// two are visually similar; the retriever never cross-matches them.
func buildMoreEvidence() []domain.Evidence {
	ibDoc := "docs/components/icon-button.md"
	swDoc := "docs/components/switch.md"
	tabsDoc := "docs/components/tabs.md"
	navDoc := "docs/components/segmented-control.md"

	return []domain.Evidence{
		// ---- IconButton 1.1.0 (superseded by 1.2.0) ----
		{
			EvidenceID: "EV-IB-1101", ComponentID: "icon-button", Version: "1.1.0",
			ReleasedAt: "2025-05-10", EffectiveFrom: "2025-05-10", ExpiresAt: "2025-11-20",
			SupersededBy: "EV-IB-1201", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "hit-area", RuleName: "命中区域", Category: "interaction",
			Excerpt:    "IconButton 1.1.0：移动端图标按钮命中区域 40×40dp，图标尺寸 20dp。",
			Values:     map[string]any{"hit_size_dp": 40, "icon_size_dp": 20},
			ChangeNote: "1.2.0 命中区域扩大到 48dp。",
			Source:     source(DocIconButton, ibDoc, "尺寸 / 移动（1.1）", "hit-11-mobile"),
		},
		{
			EvidenceID: "EV-IB-1102", ComponentID: "icon-button", Version: "1.1.0",
			ReleasedAt: "2025-05-10", EffectiveFrom: "2025-05-10", ExpiresAt: "2025-11-20",
			SupersededBy: "EV-IB-1202", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "icon-size", RuleName: "图标尺寸", Category: "visual",
			Excerpt:    "IconButton 1.1.0：桌面端图标按钮盒子 28×28px，图标 14px。",
			Values:     map[string]any{"box_px": 28, "icon_px": 14},
			ChangeNote: "1.2.0 桌面盒子调整为 32px、图标 16px。",
			Source:     source(DocIconButton, ibDoc, "尺寸 / 桌面（1.1）", "icon-11-desktop"),
		},
		// ---- IconButton 1.2.0 (current) ----
		{
			EvidenceID: "EV-IB-1201", ComponentID: "icon-button", Version: "1.2.0",
			ReleasedAt: "2025-11-20", EffectiveFrom: "2025-11-20", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "hit-area", RuleName: "命中区域", Category: "interaction",
			Excerpt: "IconButton 1.2.0：移动端图标按钮命中区域 48×48dp，图标 24dp 并居中，视觉图标不得小于 24dp。",
			Values:  map[string]any{"hit_size_dp": 48, "icon_size_dp": 24},
			Source:  source(DocIconButton, ibDoc, "尺寸 / 移动（1.2）", "hit-12-mobile"),
		},
		{
			EvidenceID: "EV-IB-1202", ComponentID: "icon-button", Version: "1.2.0",
			ReleasedAt: "2025-11-20", EffectiveFrom: "2025-11-20", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "icon-size", RuleName: "图标尺寸", Category: "visual",
			Excerpt: "IconButton 1.2.0：桌面端图标按钮盒子 32×32px，图标 16px。",
			Values:  map[string]any{"box_px": 32, "icon_px": 16},
			Source:  source(DocIconButton, ibDoc, "尺寸 / 桌面（1.2）", "icon-12-desktop"),
		},
		{
			EvidenceID: "EV-IB-1203", ComponentID: "icon-button", Version: "1.2.0",
			ReleasedAt: "2025-11-20", EffectiveFrom: "2025-11-20", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "accessibility-label", RuleName: "无障碍名称", Category: "accessibility",
			Excerpt: "IconButton 1.2.0：纯图标按钮必须提供无障碍名称（Web 为 aria-label，移动端为 contentDescription），图标与背景对比度不低于 4.5:1。",
			Values:  map[string]any{"require_aria_label": true, "min_contrast_ratio": 4.5},
			Source:  source(DocIconButton, ibDoc, "无障碍 / 命名", "a11y-label"),
		},
		// ---- Switch 3.0.0 -> 3.1.0 ----
		{
			EvidenceID: "EV-SW-3001", ComponentID: "switch", Version: "3.0.0",
			ReleasedAt: "2025-08-01", EffectiveFrom: "2025-08-01", ExpiresAt: "2026-03-01",
			SupersededBy: "EV-SW-3101", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "track-metrics", RuleName: "轨道与滑块尺寸", Category: "layout",
			Excerpt:    "Switch 3.0.0：移动端开关轨道 52×32dp，滑块直径 28dp。",
			Values:     map[string]any{"track_width_dp": 52, "track_height_dp": 32, "thumb_dp": 28},
			ChangeNote: "3.1.0 轨道宽度调整为 56dp。",
			Source:     source(DocSwitch, swDoc, "尺寸 / 移动（3.0）", "track-30-mobile"),
		},
		{
			EvidenceID: "EV-SW-3002", ComponentID: "switch", Version: "3.0.0",
			ReleasedAt: "2025-08-01", EffectiveFrom: "2025-08-01", ExpiresAt: "2026-03-01",
			SupersededBy: "EV-SW-3102", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "track-metrics", RuleName: "轨道与滑块尺寸", Category: "layout",
			Excerpt:    "Switch 3.0.0：桌面端开关轨道 40×22px，滑块直径 18px。",
			Values:     map[string]any{"track_width_px": 40, "track_height_px": 22, "thumb_px": 18},
			ChangeNote: "3.1.0 轨道调整为 44×24px，滑块 20px。",
			Source:     source(DocSwitch, swDoc, "尺寸 / 桌面（3.0）", "track-30-desktop"),
		},
		{
			EvidenceID: "EV-SW-3101", ComponentID: "switch", Version: "3.1.0",
			ReleasedAt: "2026-03-01", EffectiveFrom: "2026-03-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "track-metrics", RuleName: "轨道与滑块尺寸", Category: "layout",
			Excerpt: "Switch 3.1.0：移动端开关轨道 56×32dp，滑块直径 28dp，文字标签位于控件右侧。",
			Values:  map[string]any{"track_width_dp": 56, "track_height_dp": 32, "thumb_dp": 28, "label_position": "end"},
			Source:  source(DocSwitch, swDoc, "尺寸 / 移动（3.1）", "track-31-mobile"),
		},
		{
			EvidenceID: "EV-SW-3102", ComponentID: "switch", Version: "3.1.0",
			ReleasedAt: "2026-03-01", EffectiveFrom: "2026-03-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "track-metrics", RuleName: "轨道与滑块尺寸", Category: "layout",
			Excerpt: "Switch 3.1.0：桌面端开关轨道 44×24px，滑块直径 20px。",
			Values:  map[string]any{"track_width_px": 44, "track_height_px": 24, "thumb_px": 20},
			Source:  source(DocSwitch, swDoc, "尺寸 / 桌面（3.1）", "track-31-desktop"),
		},
		{
			EvidenceID: "EV-SW-3103", ComponentID: "switch", Version: "3.1.0",
			ReleasedAt: "2026-03-01", EffectiveFrom: "2026-03-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "interaction", RuleName: "交互与键盘", Category: "interaction",
			Excerpt: "Switch 3.1.0：切换动画时长 150ms；支持键盘 Space/Enter 切换，焦点态可见。",
			Values:  map[string]any{"toggle_animation_ms": 150, "keyboard_support": true},
			Source:  source(DocSwitch, swDoc, "交互 / 键盘", "interaction"),
		},
		// ---- Tabs 2.3.0 (current) ----
		{
			EvidenceID: "EV-TAB-2301", ComponentID: "tabs", Version: "2.3.0",
			ReleasedAt: "2026-02-10", EffectiveFrom: "2026-02-10", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "tab-sizing", RuleName: "标签尺寸", Category: "layout",
			Excerpt: "Tabs 2.3.0：移动端标签最小宽度 72dp、高度 44dp，标签超出容器时可横向滚动，激活指示器高度 2dp。",
			Values:  map[string]any{"min_tab_width_dp": 72, "tab_height_dp": 44, "scrollable": true, "indicator_height_dp": 2},
			Source:  source(DocTabs, tabsDoc, "尺寸 / 移动", "size-mobile"),
		},
		{
			EvidenceID: "EV-TAB-2302", ComponentID: "tabs", Version: "2.3.0",
			ReleasedAt: "2026-02-10", EffectiveFrom: "2026-02-10", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "tab-sizing", RuleName: "标签尺寸", Category: "layout",
			Excerpt: "Tabs 2.3.0：桌面端标签水平内边距 16px、高度 40px，激活指示器高度 2px。",
			Values:  map[string]any{"tab_padding_h_px": 16, "tab_height_px": 40, "indicator_height_px": 2},
			Source:  source(DocTabs, tabsDoc, "尺寸 / 桌面", "size-desktop"),
		},
		{
			EvidenceID: "EV-TAB-2303", ComponentID: "tabs", Version: "2.3.0",
			ReleasedAt: "2026-02-10", EffectiveFrom: "2026-02-10", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "a11y-semantics", RuleName: "语义与方向键", Category: "accessibility",
			Excerpt: "Tabs 2.3.0：使用 tablist/tab/tabpanel 语义，支持左右方向键在标签间移动焦点。",
			Values:  map[string]any{"role": "tablist", "arrow_navigation": true},
			Source:  source(DocTabs, tabsDoc, "无障碍 / 语义", "a11y"),
		},
		// ---- SegmentedControl 1.0.0 -> 1.0.4 (similar to tabs, isolated) ----
		{
			EvidenceID: "EV-SC-1001", ComponentID: "segmented-control", Version: "1.0.0",
			ReleasedAt: "2025-11-01", EffectiveFrom: "2025-11-01", ExpiresAt: "2026-04-01",
			SupersededBy: "EV-SC-1041", Status: domain.StatusSuperseded,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "segment-metrics", RuleName: "分段尺寸", Category: "layout",
			Excerpt:    "SegmentedControl 1.0.0：移动端分段高度 36dp、圆角 6dp。",
			Values:     map[string]any{"segment_height_dp": 36, "radius_dp": 6},
			ChangeNote: "1.0.4 高度调整为 40dp、圆角 8dp。",
			Source:     source(DocNavigation, navDoc, "尺寸 / 移动（1.0）", "seg-10-mobile"),
		},
		{
			EvidenceID: "EV-SC-1041", ComponentID: "segmented-control", Version: "1.0.4",
			ReleasedAt: "2026-04-01", EffectiveFrom: "2026-04-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile}, Pages: []string{"*"},
			RuleKey: "segment-metrics", RuleName: "分段尺寸", Category: "layout",
			Excerpt: "SegmentedControl 1.0.4：移动端分段高度 40dp、圆角 8dp，单段最小宽度 64dp。",
			Values:  map[string]any{"segment_height_dp": 40, "radius_dp": 8, "min_segment_width_dp": 64},
			Source:  source(DocNavigation, navDoc, "尺寸 / 移动（1.0.4）", "seg-104-mobile"),
		},
		{
			EvidenceID: "EV-SC-1042", ComponentID: "segmented-control", Version: "1.0.4",
			ReleasedAt: "2026-04-01", EffectiveFrom: "2026-04-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "segment-metrics", RuleName: "分段尺寸", Category: "layout",
			Excerpt: "SegmentedControl 1.0.4：桌面端分段高度 32px、圆角 6px，单段最小宽度 56px。",
			Values:  map[string]any{"segment_height_px": 32, "radius_px": 6, "min_segment_width_px": 56},
			Source:  source(DocNavigation, navDoc, "尺寸 / 桌面（1.0.4）", "seg-104-desktop"),
		},
		{
			EvidenceID: "EV-SC-1043", ComponentID: "segmented-control", Version: "1.0.4",
			ReleasedAt: "2026-04-01", EffectiveFrom: "2026-04-01", Status: domain.StatusActive,
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop}, Pages: []string{"*"},
			RuleKey: "selection-token", RuleName: "选中态配色", Category: "visual",
			Excerpt: "SegmentedControl 1.0.4：选中段使用主色背景与白色文字，未选中段透明背景；选中文字对比度不低于 4.5:1。",
			Values:  map[string]any{"selected_bg_token": "color-primary", "unselected_bg": "transparent", "min_contrast_ratio": 4.5},
			Source:  source(DocNavigation, navDoc, "状态 / 选中", "selection"),
		},
	}
}
