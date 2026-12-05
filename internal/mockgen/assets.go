package mockgen

import (
	"fmt"

	"designspec/internal/domain"
)

// AssetContents returns the local mock design-draft assets keyed by the
// data-relative asset_path used by DraftRef.AssetPath.
func AssetContents() map[string]string {
	return map[string]string{
		"assets/draft-checkout/button-primary-mobile.svg": svgDoc(375, 812, `
  <rect x="24" y="720" width="327" height="56" rx="12" fill="#2563eb"/>
  <text x="187" y="755" text-anchor="middle" font-size="16" font-weight="600" fill="#ffffff">去结算 · Button 2.0.0 mobile 48dp</text>
  <rect x="24" y="776" width="327" height="16" fill="#f8fafc"/>`),
		"assets/draft-checkout/icon-close.svg": svgDoc(48, 48, `
  <rect x="0" y="0" width="48" height="48" rx="24" fill="transparent"/>
  <path d="M16 16 L32 32 M32 16 L16 32" stroke="#0f172a" stroke-width="2.4" stroke-linecap="round"/>
  <text x="24" y="46" text-anchor="middle" font-size="7" fill="#64748b">IconButton 1.2.0 hit 48</text>`),
		"assets/draft-checkout/button-primary-desktop.svg": svgDoc(320, 96, `
  <rect x="24" y="30" width="160" height="36" rx="8" fill="#2563eb"/>
  <text x="104" y="53" text-anchor="middle" font-size="14" fill="#ffffff">提交订单 · 36px</text>
  <text x="24" y="86" font-size="10" fill="#64748b">Button 2.0.0 desktop radius 8 / min-width 88</text>`),
		"assets/draft-settings/button-save-v14.svg": svgDoc(240, 80, `
  <rect x="16" y="24" width="96" height="32" rx="6" fill="#2563eb"/>
  <text x="64" y="45" text-anchor="middle" font-size="14" fill="#ffffff">保存 · 1.4.0</text>
  <text x="16" y="72" font-size="10" fill="#b91c1c">旧版：desktop height 32 / radius 6（已过期）</text>`),
		"assets/draft-settings/switch-bad-version.svg": svgDoc(200, 80, `
  <rect x="16" y="28" width="44" height="24" rx="12" fill="#2563eb"/>
  <circle cx="48" cy="40" r="10" fill="#ffffff"/>
  <text x="72" y="44" font-size="12" fill="#0f172a">通知开关</text>
  <text x="16" y="70" font-size="10" fill="#64748b">asset exists; draft pins switch 9.9.9 (unknown)</text>`),
		"assets/draft-tampered/button-old.svg": svgDoc(240, 80, `
  <rect x="16" y="24" width="96" height="44" rx="8" fill="#2563eb"/>
  <text x="64" y="52" text-anchor="middle" font-size="16" fill="#ffffff">旧按钮 1.4.0</text>
  <text x="16" y="76" font-size="10" fill="#b91c1c">file content changed after reference checksum was recorded</text>`),
	}
}

func svgDoc(w, h int, body string) string {
	tpl := "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%d\" height=\"%d\" viewBox=\"0 0 %d %d\">\n<rect width=\"100%%\" height=\"100%%\" fill=\"#ffffff\"/>\n%s\n</svg>\n"
	return fmt.Sprintf(tpl, w, h, w, h, body)
}

// SourceDocs returns the mock specification source documents whose SHA-256
// fingerprints are attached to evidence provenance.
func SourceDocs() map[string]string {
	return map[string]string{
		"docs/components/button.md": "# Button 设计规范（本地 mock）\n\n" +
			"## 2.0.0（2026-01-15 发布，当前）\n- 移动端触控区域 48x48dp，高度 48dp，圆角 12dp。\n" +
			"- 桌面端高度 36px，圆角 8px，最小宽度 88px。\n- 对比度不低于 4.5:1。\n" +
			"## 1.4.0（2025-09-01 发布，2026-01-15 失效）\n- 移动 44dp / 圆角 8dp；桌面 32px / 圆角 6px。\n" +
			"## 1.0.0（2024-03-01 发布，2025-09-01 失效）\n- 移动触控 40dp。\n" +
			"## 2.1.0 预览（计划 2027-06-01 发布）\n- 加载态内置指示器。\n",
		"docs/components/icon-button.md": "# IconButton 设计规范（本地 mock）\n\n" +
			"## 1.2.0（2025-11-20，当前）\n- 移动端命中区域 48dp、图标 24dp；桌面盒子 32px、图标 16px。\n" +
			"- 必须提供无障碍名称。\n## 1.1.0（2025-05-10，2025-11-20 失效）\n- 移动命中 40dp；桌面盒子 28px。\n" +
			"注意：IconButton 与 Button 视觉相似，但规则按组件标识独立维护，不自动共用。\n",
		"docs/components/switch.md": "# Switch 设计规范（本地 mock）\n\n" +
			"## 3.1.0（2026-03-01，当前）\n- 移动轨道 56x32dp、滑块 28dp；桌面 44x24px、滑块 20px。\n" +
			"- 动画 150ms，支持键盘。\n## 3.0.0（2025-08-01，2026-03-01 失效）\n- 移动轨道 52x32dp；桌面 40x22px。\n",
		"docs/components/tabs.md": "# Tabs 设计规范（本地 mock）\n\n" +
			"## 2.3.0（2026-02-10，当前）\n- 移动最小宽度 72dp、高 44dp、可滚动；桌面内边距 16px、高 40px。\n" +
			"- tablist 语义与方向键导航。\n",
		"docs/components/segmented-control.md": "# SegmentedControl 设计规范（本地 mock）\n\n" +
			"## 1.0.4（2026-04-01，当前）\n- 移动分段高 40dp、圆角 8dp、最小宽 64dp；桌面高 32px、圆角 6px、最小宽 56px。\n" +
			"## 1.0.0（2025-11-01，2026-04-01 失效）\n- 移动分段高 36dp、圆角 6dp。\n" +
			"注意：SegmentedControl 与 Tabs 相似但属于不同组件标识，规则互不继承。\n",
	}
}

// buildDrafts returns the design-draft fixtures. Checksum placeholders are
// resolved by Build using AssetContents; intentional faults are preserved.
func buildDrafts() []domain.DesignDraft {
	return []domain.DesignDraft{
		{
			DraftID: "DRAFT-CHECKOUT-2026Q4", Title: "结算流程设计稿（2026 Q4）",
			Designer: "林岚", UpdatedAt: "2026-11-20",
			References: []domain.DraftRef{
				{RefID: "REF-001", ComponentID: "button", Version: "2.0.0",
					AssetPath: "assets/draft-checkout/button-primary-mobile.svg", Role: "primary-cta-mobile"},
				{RefID: "REF-002", ComponentID: "icon-button", Version: "1.2.0",
					AssetPath: "assets/draft-checkout/icon-close.svg", Role: "close-icon"},
				{RefID: "REF-003", ComponentID: "button", Version: "2.0.0",
					AssetPath: "assets/draft-checkout/button-primary-desktop.svg", Role: "primary-cta-desktop"},
			},
		},
		{
			DraftID: "DRAFT-SETTINGS-OLD", Title: "设置页旧版设计稿",
			Designer: "陈默", UpdatedAt: "2026-08-10",
			References: []domain.DraftRef{
				{RefID: "REF-010", ComponentID: "button", Version: "1.4.0",
					AssetPath: "assets/draft-settings/button-save-v14.svg", Role: "save-button"},
				{RefID: "REF-011", ComponentID: "switch", Version: "9.9.9",
					AssetPath: "assets/draft-settings/switch-bad-version.svg", Role: "notification-switch"},
			},
		},
		{
			DraftID: "DRAFT-TAMPERED", Title: "被外部工具改写的按钮稿",
			Designer: "mock", UpdatedAt: "2026-11-30",
			References: []domain.DraftRef{
				{RefID: "REF-020", ComponentID: "button", Version: "1.4.0",
					AssetPath: "assets/draft-tampered/button-old.svg",
					SHA256:    "0000000000000000000000000000000000000000000000000000000000000000",
					Role:      "save-button-tampered"},
			},
		},
		{
			DraftID: "DRAFT-MISSING-ASSET", Title: "通知中心稿（资源缺失）",
			Designer: "mock", UpdatedAt: "2026-12-01",
			References: []domain.DraftRef{
				{RefID: "REF-030", ComponentID: "tabs", Version: "2.3.0",
					AssetPath: "assets/draft-missing/tabs.svg", Role: "filter-tabs"},
			},
		},
	}
}
