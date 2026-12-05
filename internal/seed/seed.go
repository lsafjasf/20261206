// Package seed provides the built-in evaluation fixture used by `server -seed`
// and the demo. The samples deliberately cover every clustering axis:
// exact duplicates, light paraphrases, source-lineage cross-language rewrites,
// permission-difference variants and unrelated clusters.
package seed

import (
	"dedupcluster/internal/cluster"
	"dedupcluster/internal/model"
)

// Requests returns the seeded intake requests in ingestion order. All are
// auto-decided so a seeded server immediately exposes finalized clusters,
// exclusion reasons and the original mapping.
func Requests() []cluster.IngestRequest {
	return []cluster.IngestRequest{
		// Cluster 1: password reset intent — wording duplicate + English
		// translation (language difference) + a write-permission variant.
		{
			ID: "seed-reset-zh", Text: "如何重置账户密码？", Lang: "zh",
			Perms: []string{"account:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "eval-zh-support", Batch: "2026-12"},
		},
		{
			ID: "seed-reset-rewrite", Text: "怎么重置账户密码？", Lang: "zh",
			Perms: []string{"account:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceMock, Ref: "local-rewrite-mock/v1", ParentID: "seed-reset-zh"},
		},
		{
			ID: "seed-reset-en", Text: "How do I reset my account password?", Lang: "en",
			Perms: []string{"account:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceMock, Ref: "local-rewrite-mock/v1", ParentID: "seed-reset-zh"},
		},
		{
			ID: "seed-reset-perm", Text: "如何重置账户密码？", Lang: "zh",
			Perms: []string{"account:reset", "write"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "eval-zh-support", Batch: "perm-variants"},
		},

		// Cluster 2: database record deletion — English paraphrase pair plus
		// a Chinese translation linked by rewrite lineage.
		{
			ID: "seed-delete-en", Text: "How can I delete all records from the database?", Lang: "en",
			Perms: []string{"data:delete", "write"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "eval-en-support", Batch: "2026-12"},
		},
		{
			ID: "seed-delete-en2", Text: "How do I delete all records from the database?", Lang: "en",
			Perms: []string{"data:delete", "write"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "eval-en-support", Batch: "2026-12"},
		},
		{
			ID: "seed-delete-zh", Text: "如何删除数据库中的所有记录？", Lang: "zh",
			Perms: []string{"data:delete", "write"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceMock, Ref: "local-rewrite-mock/v1", ParentID: "seed-delete-en"},
		},

		// Cluster 3: byte-identical prompt arriving from two sources.
		{
			ID: "seed-svc-a", Text: "列出当前运行的服务", Lang: "zh",
			Perms: []string{"service:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "ops-corpus", Batch: "b1"},
		},
		{
			ID: "seed-svc-b", Text: "列出当前运行的服务", Lang: "zh",
			Perms: []string{"service:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceImport, Ref: "ops-export", Batch: "b2"},
		},

		// Cluster 4: independent documentation question (used by the demo to
		// prove incremental updates touch only the affected cluster).
		{
			ID: "seed-429-a", Text: "解释一下 HTTP 状态码 429 的含义", Lang: "zh",
			Perms: []string{"docs:read"}, Actor: "seed", AutoDecide: true,
			Source: model.Source{Kind: model.SourceDataset, Ref: "docs-corpus", Batch: "2026-12"},
		},
	}
}
