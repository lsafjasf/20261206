package mockdata

// Sources returns the candidate replacement sources exposed by the mock.
func Sources(base string) []Source {
	go124Facts := []string{
		"Go 1.24.0 发布日期为 2025-02-11。",
		"标准库新增 crypto/mlkem 后量子密钥封装包。",
		"os.Root 提供限制在目录内的文件操作。",
	}
	return []Source{
		{
			ID: "src-go124-mirror", CitationID: "cite-go124-release",
			URL: base + "/mirror/go124-release", Kind: "mirror",
			Title:          "Go 1.24 发布说明：标准库更新（本地镜像）",
			Publisher:      "Local Citation Mirror",
			PublishedAt:    "2025-02-11T00:00:00Z",
			DOI:            "10.5555/citationrepair.mock.go124",
			ArticleID:      "article-go124-release",
			Authors:        []string{"Go Team"},
			Excerpt:        "本地镜像完整保留发布日期、文章编号和三条关键事实。",
			KeyFacts:       go124Facts,
			EquivalenceKey: "article-go124-release",
			MirrorOf:       "article-go124-release",
		},
		{
			ID: "src-go124-redirect", CitationID: "cite-go124-redirect",
			URL: base + "/redirect/go124-release", Kind: "redirect",
			Title:          "Go 1.24 发布说明：标准库更新（重定向样本）",
			Publisher:      "Go Project Redirect Gate",
			PublishedAt:    "2025-02-11T00:00:00Z",
			DOI:            "10.5555/citationrepair.mock.go124",
			ArticleID:      "article-go124-release",
			Authors:        []string{"Go Team"},
			Excerpt:        "旧入口通过 302 跳转到规范页面，跳转后内容与原引用一致。",
			KeyFacts:       go124Facts,
			EquivalenceKey: "article-go124-release",
			RedirectsTo:    base + "/canonical/go124-release",
		},
		{
			ID: "src-go124-title-decoy", CitationID: "cite-title-decoy",
			URL: base + "/sources/go124-title-similar", Kind: "candidate",
			Title:       "Go 1.24 发布说明：标准库新特性综述",
			Publisher:   "Title Similarity Blog",
			PublishedAt: "2025-03-18T00:00:00Z",
			DOI:         "10.5555/citationrepair.mock.go125-preview",
			ArticleID:   "article-go125-preview",
			Excerpt:     "这是标题相似的诱饵页面，实际讨论 Go 1.25 预览，发布时间和文章编号均不同。",
			KeyFacts: []string{
				"页面属于 Go 1.25 预览",
				"发布时间为 2025-03-18",
				"标题借用 Go 1.24 关键词",
			},
		},
		{
			ID: "src-dedupe-mirror", CitationID: "cite-dedupe-1",
			URL: base + "/mirror/dedupe-article", Kind: "mirror",
			Title:       "去重样本：镜像引用核对规范（镜像）",
			Publisher:   "Local Citation Mirror",
			PublishedAt: "2026-01-15T00:00:00Z",
			DOI:         "10.5555/citationrepair.mock.dedupe",
			ArticleID:   "article-dedupe-2026",
			Excerpt:     "两个旧引用指向同一失效 URL，投递前按规范化 URL 去重。",
			KeyFacts: []string{
				"去重样本文章发布于 2026-01-15。",
				"同一镜像可被多个重复引用指向。",
			},
			EquivalenceKey: "article-dedupe-2026",
			MirrorOf:       "article-dedupe-2026",
		},
		{
			ID: "src-partial-ok-mirror", CitationID: "cite-partial-ok",
			URL: base + "/mirror/partial-ok", Kind: "mirror",
			Title:       "部分失败批次中的成功镜像（镜像）",
			Publisher:   "Reliable Mirror",
			PublishedAt: "2026-01-20T00:00:00Z",
			DOI:         "10.5555/citationrepair.mock.partial-ok",
			ArticleID:   "article-partial-ok",
			Excerpt:     "即使同批次另一个候选返回 500，本成功项仍必须保留。",
			KeyFacts: []string{
				"成功项的镜像发布时间为 2026-01-20。",
				"成功项证据完整且可回读。",
			},
			EquivalenceKey: "article-partial-ok",
			MirrorOf:       "article-partial-ok",
		},
		{
			ID: "src-partial-flaky", CitationID: "cite-partial-bad",
			URL: base + "/sources/partial-flaky", Kind: "candidate",
			Title:       "部分失败批次中的故障候选",
			Publisher:   "Flaky Source",
			PublishedAt: "2026-01-20T00:00:00Z",
			DOI:         "10.5555/citationrepair.mock.partial-bad",
			ArticleID:   "article-partial-bad",
			Excerpt:     "该端点稳定返回 500，用于验证部分失败隔离。",
			KeyFacts: []string{
				"故障候选应返回 500。",
			},
		},
	}
}

// CitationRecords returns the HTTP behaviour of each original citation URL.
func CitationRecords() []CitationRecord {
	return []CitationRecord{
		{URL: "/citations/go124-release-old", StatusCode: 404, Body: "citation removed: go124-release-old (HTTP 404)"},
		{URL: "/citations/go124-redirect-old", StatusCode: 410, Body: "citation gone: go124-redirect-old (HTTP 410)"},
		{URL: "/citations/go124-title-old", StatusCode: 404, Body: "citation removed: go124-title-old (HTTP 404)"},
		{URL: "/citations/dedupe-article-old", StatusCode: 404, Body: "citation removed: dedupe-article-old (HTTP 404)"},
		{URL: "/citations/partial-ok-old", StatusCode: 404, Body: "citation removed: partial-ok-old (HTTP 404)"},
		{URL: "/citations/partial-bad-old", StatusCode: 404, Body: "citation removed: partial-bad-old (HTTP 404)"},
		{URL: "/citations/healthy-current", StatusCode: 200, Body: ""},
	}
}
