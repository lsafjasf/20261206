package knowledge

import "time"

func seedCatalog(now time.Time) Catalog {
	now = now.UTC().Truncate(time.Second)

	sources := []Source{
		{
			ID:         "src-climate",
			Title:      "IPCC AR6 气候摘要",
			Publisher:  "IPCC",
			ContentKey: "climate-ar6",
			AlternativeMaterials: []Alternative{
				{ID: "alt-climate-open", Title: "公开气候简报", URL: "https://example.local/climate-brief", Note: "可替代引用的开放资料"},
				{ID: "alt-climate-wmo", Title: "WMO 气候状态报告", URL: "https://example.local/wmo", Note: "同一主题的政府间资料"},
			},
		},
		{
			ID:         "src-regional",
			Title:      "长三角水资源年报",
			Publisher:  "区域水务联合体",
			ContentKey: "water-yrd",
			AlternativeMaterials: []Alternative{
				{ID: "alt-water-open", Title: "公开水资源统计", URL: "https://example.local/water-open", Note: "区域年度公开数据"},
			},
		},
		{
			ID:         "src-market",
			Title:      "全球市场数据 2025",
			Publisher:  "Market Atlas",
			ContentKey: "market-2025",
			AlternativeMaterials: []Alternative{
				{ID: "alt-market-open", Title: "公开市场摘要", URL: "https://example.local/market-open", Note: "仅含聚合指标"},
			},
		},
		{
			ID:         "src-open",
			Title:      "Open Knowledge 开放镜像",
			Publisher:  "Open Knowledge Foundation",
			ContentKey: "open-mirror",
		},
		{
			ID:         "src-policy",
			Title:      "数据治理政策汇编",
			Publisher:  "EU Data Council",
			ContentKey: "governance-eu",
			AlternativeMaterials: []Alternative{
				{ID: "alt-policy-public", Title: "公开政策摘要", URL: "https://example.local/policy-summary", Note: "不含受限附件"},
			},
		},
	}

	licenses := []License{
		newSeedLicense("lic-climate-research", "src-climate", []string{"*"}, []string{"research", "internal"}, now.Add(-30*24*time.Hour), now.Add(36*time.Hour), now),
		newSeedLicense("lic-regional-research", "src-regional", []string{"cn", "apac"}, []string{"research"}, now.Add(-90*24*time.Hour), now.Add(20*24*time.Hour), now),
		newSeedLicense("lic-market-commercial", "src-market", []string{"global", "us", "eu"}, []string{"commercial"}, now.Add(-30*24*time.Hour), now.Add(8*time.Hour), now),
		newSeedLicense("lic-open-all", "src-open", []string{"*"}, []string{"*"}, now.Add(-365*24*time.Hour), now.Add(400*24*time.Hour), now),
		newSeedLicense("lic-policy-compliance", "src-policy", []string{"eu"}, []string{"compliance"}, now.Add(-30*24*time.Hour), now.Add(12*time.Hour), now),
	}

	return Catalog{
		Revision:  1,
		UpdatedAt: now,
		Sources:   sources,
		Licenses:  licenses,
	}
}

func newSeedLicense(id, sourceID string, regions, purposes []string, startsAt, expiresAt, updatedAt time.Time) License {
	return License{
		ID:        id,
		SourceID:  sourceID,
		Version:   1,
		Regions:   regions,
		Purposes:  purposes,
		Effect:    EffectAllow,
		StartsAt:  startsAt.UTC().Truncate(time.Second),
		ExpiresAt: expiresAt.UTC().Truncate(time.Second),
		UpdatedAt: updatedAt.UTC().Truncate(time.Second),
	}
}
