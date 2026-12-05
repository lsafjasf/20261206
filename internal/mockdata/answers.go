package mockdata

// Answers returns the six old answers that the repair batch has to process.
func SeedAnswers(base string) []Answer {
	go124Facts := []string{
		"Go 1.24.0 发布日期为 2025-02-11。",
		"标准库新增 crypto/mlkem 后量子密钥封装包。",
		"os.Root 提供限制在目录内的文件操作。",
	}
	go124Citation := func(id, label, path string) Citation {
		return Citation{
			ID: id, Label: label, URL: base + path,
			Title:           "Go 1.24 发布说明：标准库更新",
			Publisher:       "Go Project",
			PublishedAt:     "2025-02-11T00:00:00Z",
			DOI:             "10.5555/citationrepair.mock.go124",
			ArticleID:       "article-go124-release",
			KeyFacts:        go124Facts,
			ExpectedExcerpt: "Go 1.24.0 was released on February 11, 2025.",
		}
	}
	return []Answer{
		{
			ID:       "answer-go124-mirror",
			Question: "Go 1.24 标准库更新如何核对来源？",
			Text:     "Go 1.24 于 2025-02-11 发布，标准库更新可由发布说明核对 [1]。镜像保留同一发布时间、DOI 和文章编号。",
			Citations: []Citation{
				go124Citation("cite-go124-release", "[1]", "/citations/go124-release-old"),
			},
		},
		{
			ID:       "answer-go124-redirect",
			Question: "旧的 Go 1.24 发布说明地址迁移后如何取证？",
			Text:     "旧发布说明地址已经失效 [1]。迁移入口会重定向到规范页面，应沿重定向链核对最终证据。",
			Citations: []Citation{
				go124Citation("cite-go124-redirect", "[1]", "/citations/go124-redirect-old"),
			},
		},
		{
			ID:       "answer-title-decoy",
			Question: "能否用标题相近的页面替换失效的 Go 1.24 引用？",
			Text:     "失效引用指向 Go 1.24 发布说明 [1]。搜索结果中有一个标题相近页面，但不能仅凭标题替换。",
			Citations: []Citation{
				go124Citation("cite-title-decoy", "[1]", "/citations/go124-title-old"),
			},
		},
		{
			ID:       "answer-dedupe",
			Question: "旧答案里的重复引用如何去重后投递？",
			Text:     "同一镜像结论被两个标记重复引用 [1]。清理投递内容时应按规范化 URL 去重，但保留审计痕迹。",
			Citations: []Citation{
				{
					ID: "cite-dedupe-1", Label: "[1]",
					URL:         base + "/citations/dedupe-article-old",
					Title:       "去重样本：镜像引用核对规范",
					Publisher:   "Citation Workshop",
					PublishedAt: "2026-01-15T00:00:00Z",
					DOI:         "10.5555/citationrepair.mock.dedupe",
					ArticleID:   "article-dedupe-2026",
					KeyFacts: []string{
						"去重样本文章发布于 2026-01-15。",
						"同一镜像可被多个重复引用指向。",
					},
				},
				{
					ID: "cite-dedupe-2", Label: "[1]",
					URL:         base + "/citations/dedupe-article-old",
					Title:       "去重样本：镜像引用核对规范",
					Publisher:   "Citation Workshop",
					PublishedAt: "2026-01-15T00:00:00Z",
					DOI:         "10.5555/citationrepair.mock.dedupe",
					ArticleID:   "article-dedupe-2026",
					KeyFacts: []string{
						"去重样本文章发布于 2026-01-15。",
						"同一镜像可被多个重复引用指向。",
					},
				},
			},
		},
		{
			ID:       "answer-partial-failure",
			Question: "批次中某个来源失败时，其他成功修复如何保留？",
			Text:     "第一项可由镜像等价证据修复 [1]；第二项候选服务返回错误 [2]。批次应部分成功并逐条留痕。",
			Citations: []Citation{
				{
					ID: "cite-partial-ok", Label: "[1]",
					URL:         base + "/citations/partial-ok-old",
					Title:       "部分失败批次中的成功镜像",
					Publisher:   "Reliable Mirror",
					PublishedAt: "2026-01-20T00:00:00Z",
					DOI:         "10.5555/citationrepair.mock.partial-ok",
					ArticleID:   "article-partial-ok",
					KeyFacts: []string{
						"成功项的镜像发布时间为 2026-01-20。",
						"成功项证据完整且可回读。",
					},
				},
				{
					ID: "cite-partial-bad", Label: "[2]",
					URL:         base + "/citations/partial-bad-old",
					Title:       "部分失败批次中的故障候选",
					Publisher:   "Flaky Source",
					PublishedAt: "2026-01-20T00:00:00Z",
					DOI:         "10.5555/citationrepair.mock.partial-bad",
					ArticleID:   "article-partial-bad",
					KeyFacts: []string{
						"故障候选应返回 500。",
					},
				},
			},
		},
		{
			ID:       "answer-healthy",
			Question: "没有失效的引用是否需要替换？",
			Text:     "当前引用仍可访问并返回一致元数据 [1]，因此校验结果应为原引用有效。",
			Citations: []Citation{
				{
					ID: "cite-healthy", Label: "[1]",
					URL:         base + "/citations/healthy-current",
					Title:       "当前可访问的标准引用",
					Publisher:   "Current Docs",
					PublishedAt: "2026-02-01T00:00:00Z",
					DOI:         "10.5555/citationrepair.mock.healthy",
					ArticleID:   "article-healthy-current",
					KeyFacts: []string{
						"原引用当前返回 200。",
					},
				},
			},
		},
	}
}
