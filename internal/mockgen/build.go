// Package mockgen is the single source of truth for the local mock design-spec
// corpus. cmd/genmock renders it to JSON and asset files under
// internal/dataset/data, which the service embeds.
package mockgen

import (
	"designspec/internal/digestx"
	"designspec/internal/domain"
)

// FixedGeneratedAt keeps generated artifacts deterministic.
const FixedGeneratedAt = "2026-12-06T00:00:00+08:00"

// Components returns the registered component identities. SimilarTo is
// informational only and never used by retrieval matching.
func Components() []domain.Component {
	return []domain.Component{
		{
			ComponentID: "button", Name: "按钮", Category: "actions",
			CurrentVersion: "2.0.0", Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			SimilarTo:   []string{"icon-button"},
			Description: "用于触发即时操作的按钮；2.0.0 起区分移动端 48dp 触控与桌面 36px 控件规格。",
		},
		{
			ComponentID: "icon-button", Name: "图标按钮", Category: "actions",
			CurrentVersion: "1.2.0", Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			SimilarTo:   []string{"button"},
			Description: "纯图标操作按钮，命中区域与无障碍命名独立成规，不沿用按钮规则。",
		},
		{
			ComponentID: "switch", Name: "开关", Category: "forms",
			CurrentVersion: "3.1.0", Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			Description: "二元状态切换控件，3.1.0 更新轨道尺寸与键盘交互。",
		},
		{
			ComponentID: "tabs", Name: "标签页", Category: "navigation",
			CurrentVersion: "2.3.0", Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			Description: "同层级内容分组切换，具备完整 tablist 语义。",
		},
		{
			ComponentID: "segmented-control", Name: "分段控制器", Category: "navigation",
			CurrentVersion: "1.0.4", Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			SimilarTo:   []string{"tabs"},
			Description: "分段式视图切换；与 Tabs 外观相似但标识、版本与规则独立。",
		},
	}
}

// Pages returns applicable pages and their pinned component versions.
func Pages() []domain.Page {
	return []domain.Page{
		{
			PageID: "page-checkout-mobile", Name: "结算页（移动端）", Path: "/checkout",
			Platforms: []string{domain.PlatformMobile},
			Bindings: []domain.PageBinding{
				{ComponentID: "button", Version: "1.4.0", Role: "primary-cta"},
				{ComponentID: "icon-button", Version: "1.2.0", Role: "close"},
			},
		},
		{
			PageID: "page-checkout-desktop", Name: "结算页（桌面端）", Path: "/checkout",
			Platforms: []string{domain.PlatformDesktop},
			Bindings: []domain.PageBinding{
				{ComponentID: "button", Version: "1.4.0", Role: "primary-cta"},
			},
		},
		{
			PageID: "page-settings", Name: "设置页", Path: "/settings",
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			Bindings: []domain.PageBinding{
				{ComponentID: "button", Version: "2.0.0", Role: "save"},
				{ComponentID: "switch", Version: "3.1.0", Role: "notification"},
			},
		},
		{
			PageID: "page-profile", Name: "个人资料页", Path: "/profile",
			Platforms: []string{domain.PlatformMobile},
			Bindings: []domain.PageBinding{
				{ComponentID: "icon-button", Version: "1.2.0", Role: "edit"},
			},
		},
		{
			PageID: "page-notifications", Name: "通知中心", Path: "/notifications",
			Platforms: []string{domain.PlatformMobile, domain.PlatformDesktop},
			Bindings: []domain.PageBinding{
				{ComponentID: "tabs", Version: "2.3.0", Role: "category-filter"},
				{ComponentID: "segmented-control", Version: "1.0.4", Role: "view-switch"},
			},
		},
	}
}

// Build assembles the complete dataset, resolving asset checksums and source
// fingerprints and sealing version snapshots.
func Build() *domain.Dataset {
	evidence := append(buildEvidence(), buildMoreEvidence()...)
	docs := SourceDocs()
	for i := range evidence {
		if content, ok := docs[evidence[i].Source.Path]; ok {
			evidence[i].Source.SHA256 = digestx.SHA256Hex([]byte(content))
		}
	}

	assets := AssetContents()
	drafts := buildDrafts()
	for d := range drafts {
		for r := range drafts[d].References {
			ref := &drafts[d].References[r]
			if ref.RefID == "REF-020" || ref.RefID == "REF-030" {
				continue // intentional checksum mismatch / missing asset fixtures
			}
			if content, ok := assets[ref.AssetPath]; ok {
				ref.SHA256 = digestx.SHA256Hex([]byte(content))
			}
		}
	}

	snapshots := buildSnapshots(evidence)
	return &domain.Dataset{
		Schema:           "designspec/mock-dataset/v1",
		GeneratedAt:      FixedGeneratedAt,
		Components:       Components(),
		Evidence:         evidence,
		Drafts:           drafts,
		VersionSnapshots: snapshots,
		Pages:            Pages(),
	}
}

func evidenceByID(evidence []domain.Evidence, ids ...string) []domain.Evidence {
	index := map[string]domain.Evidence{}
	for _, e := range evidence {
		index[e.EvidenceID] = e
	}
	out := make([]domain.Evidence, 0, len(ids))
	for _, id := range ids {
		if e, ok := index[id]; ok {
			out = append(out, e)
		}
	}
	return out
}

func sealedSnapshot(id, component, version, released, created string, ids []string, evidence []domain.Evidence, tamperedDigest bool) domain.VersionSnapshot {
	evs := evidenceByID(evidence, ids...)
	ruleDigest := digestx.RuleDigest(evs)
	snap := domain.VersionSnapshot{
		SnapshotID: id, ComponentID: component, Version: version,
		ReleasedAt: released, CreatedAt: created, EvidenceIDs: ids,
		RuleDigest: ruleDigest,
	}
	if tamperedDigest {
		snap.RuleDigest = "0000000000000000000000000000000000000000000000000000000000000000"
	}
	snap.SnapshotDigest = digestx.SnapshotDigest(snap)
	return snap
}

func buildSnapshots(evidence []domain.Evidence) []domain.VersionSnapshot {
	return []domain.VersionSnapshot{
		sealedSnapshot("SNAP-button-1.4.0", "button", "1.4.0", "2025-09-01", "2025-09-01T10:00:00+08:00",
			[]string{"EV-BTN-1401", "EV-BTN-1402", "EV-BTN-1403", "EV-BTN-1404", "EV-BTN-1405"}, evidence, false),
		sealedSnapshot("SNAP-button-2.0.0", "button", "2.0.0", "2026-01-15", "2026-01-15T09:30:00+08:00",
			[]string{"EV-BTN-2001", "EV-BTN-2002", "EV-BTN-2003", "EV-BTN-2004", "EV-BTN-2005", "EV-BTN-2006", "EV-BTN-2007"}, evidence, false),
		sealedSnapshot("SNAP-icon-button-1.2.0", "icon-button", "1.2.0", "2025-11-20", "2025-11-20T14:00:00+08:00",
			[]string{"EV-IB-1201", "EV-IB-1202", "EV-IB-1203"}, evidence, false),
		sealedSnapshot("SNAP-switch-3.1.0", "switch", "3.1.0", "2026-03-01", "2026-03-01T11:00:00+08:00",
			[]string{"EV-SW-3101", "EV-SW-3102", "EV-SW-3103"}, evidence, false),
		sealedSnapshot("SNAP-tabs-2.3.0", "tabs", "2.3.0", "2026-02-10", "2026-02-10T16:00:00+08:00",
			[]string{"EV-TAB-2301", "EV-TAB-2302", "EV-TAB-2303"}, evidence, false),
		sealedSnapshot("SNAP-tabs-2.3.0-tampered", "tabs", "2.3.0", "2026-02-10", "2026-02-11T09:00:00+08:00",
			[]string{"EV-TAB-2301", "EV-TAB-2302", "EV-TAB-2303"}, evidence, true),
	}
}
