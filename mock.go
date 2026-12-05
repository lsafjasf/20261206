package main

import (
	"crypto/sha256"
	"encoding/hex"
)

func answerID(pairID, modelID string) string {
	sum := sha256.Sum256([]byte(pairID + ":" + modelID))
	return "ans-" + hex.EncodeToString(sum[:])[:10]
}

func seedModels() []Model {
	ids := []string{
		"mock-atlas", "mock-compass",
		"mock-quality", "mock-shaky",
		"mock-verbose", "mock-concise",
		"mock-good", "mock-bad",
	}
	out := make([]Model, 0, len(ids))
	for _, id := range ids {
		out = append(out, Model{ID: id, Kind: "local-mock"})
	}
	return out
}

func seedIdentities() []IdentityRecord {
	return []IdentityRecord{
		{ModelID: "mock-atlas", Name: "Atlas 地图模型（本地模拟）"},
		{ModelID: "mock-compass", Name: "Compass 方位模型（本地模拟）"},
		{ModelID: "mock-quality", Name: "Quality 严谨模型（本地模拟）"},
		{ModelID: "mock-shaky", Name: "Shaky 含糊模型（本地模拟）"},
		{ModelID: "mock-verbose", Name: "Verbose 冗长模型（本地模拟）"},
		{ModelID: "mock-concise", Name: "Concise 精炼模型（本地模拟）"},
		{ModelID: "mock-good", Name: "Good 工程模型（本地模拟）"},
		{ModelID: "mock-bad", Name: "Bad 臆造模型（本地模拟）"},
	}
}

func seedSources() []Source {
	return []Source{
		{ID: "src-go-net-http", Title: "Go 标准库 net/http 文档", URL: "https://pkg.go.dev/net/http"},
		{ID: "src-go-servemux", Title: "Go 1.22+ ServeMux 路由模式", URL: "https://pkg.go.dev/net/http#ServeMux"},
		{ID: "src-forum-hearsay", Title: "论坛传闻：http.Serve 已废弃", URL: "https://example.invalid/forum/deprecated"},
		{ID: "src-go-errors", Title: "Go 博客：错误处理惯例", URL: "https://go.dev/blog/error-handling-and-go"},
		{ID: "src-style-verbose", Title: "冗长措辞风格指南", URL: "https://example.invalid/style/verbose"},
		{ID: "src-go-context", Title: "Go 标准库 context 文档", URL: "https://pkg.go.dev/context"},
	}
}

func claims(items ...struct {
	t string
	c bool
}) []Claim {
	out := make([]Claim, 0, len(items))
	for _, it := range items {
		out = append(out, Claim{Text: it.t, Correct: it.c})
	}
	return out
}

func cl(t string, c bool) struct {
	t string
	c bool
} {
	return struct {
		t string
		c bool
	}{t, c}
}
