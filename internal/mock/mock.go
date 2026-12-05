// Package mock 提供本地的矛盾引用说明数据源，不依赖任何外部服务。
package mock

import (
	"crypto/sha256"
	"encoding/hex"

	"arbiter/internal/domain"
)

// Source 生成本地确定性的矛盾数据。
type Source struct{}

// New 创建本地 mock 数据源。
func New() *Source { return &Source{} }

// Fetch 返回同一主张/引用/版本下互相冲突的两份说明。
func (Source) Fetch(claimID, citationID, version string) domain.Contradiction {
	key := domain.ChainKey{
		ClaimID:       claimID,
		CitationID:    citationID,
		AnnotationVer: version,
	}
	snippet := "营收同比增长 12%，但剔除一次性资产处置后主营业务利润下降 4%。"
	sum := sha256.Sum256([]byte(claimID + citationID + version + snippet))
	citation := domain.Citation{
		ID:      citationID,
		Source:  "local-mock://earnings-note.md",
		Locator: "section:2#para:1",
		Snippet: snippet,
		Sha256:  hex.EncodeToString(sum[:]),
	}
	positions := []domain.Position{
		{
			AnnotatorID:      "mock-annotator-a",
			Verdict:          domain.VerdictSupports,
			Reason:           "引用文本明确写出营收同比增长 12%，支持主张。",
			Sources:          []string{"local-mock://earnings-note.md#revenue"},
			ProcessingStatus: domain.ProcReceived,
		},
		{
			AnnotatorID:      "mock-annotator-b",
			Verdict:          domain.VerdictRefutes,
			Reason:           "同段指出主营利润下降 4%，引用与主张的盈利口径相矛盾。",
			Sources:          []string{"local-mock://earnings-note.md#core-profit"},
			ProcessingStatus: domain.ProcConflicted,
		},
	}
	return domain.Contradiction{Key: key, Citation: citation, Positions: positions}
}
