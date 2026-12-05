// Package mock supplies deterministic local sample data: a document with
// a digital first version, a re-flowed second version (paragraph numbers
// shift) and a scanned/OCR third version, plus annotations authored by
// several reviewers against the first version.
package mock

import (
	"time"

	"github.com/lsafjasf/20261206/internal/model"
	"github.com/lsafjasf/20261206/internal/textutil"
)

var (
	t1 = time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	t2 = time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	t3 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
)

func para(id, number, text string, scanned bool) model.Paragraph {
	return model.Paragraph{
		ID:       id,
		Number:   number,
		Text:     text,
		TextHash: textutil.Hash(text),
		Scanned:  scanned,
	}
}

// SampleTexts centralizes paragraph texts so versions can reuse them.
const (
	TextGoodFaith   = "合同各方应本着诚信原则履行本协议项下的全部义务。"
	TextPayment     = "付款条件以附件三所列里程碑为准，逾期付款按日计息。"
	TextIP          = "知识产权归开发方所有，委托方获得非独占使用许可。"
	TextNDA         = "保密义务在协议终止后继续有效，期限为三年。"
	TextDispute     = "争议解决优先采用友好协商，协商不成提交仲裁。"
	TextDisputeV2   = "争议解决优先采用友好协商，协商不成提交上海仲裁。"
	TextEffective   = "本协议自双方签字盖章之日起生效。"
	TextAppendix    = "附录A定义验收标准与性能指标。"
	TextAmendment   = "任何修改须以书面形式作出并由双方授权代表签署。"
	TextForceMajure = "不可抗力事件导致的延迟不构成违约，但应及时通知对方。"
	TextLegacy      = "旧版数据格式应在迁移完成后销毁。"

	// OCR-mangled variants used by the scanned sample.
	TextGoodFaithOCR = "合同各方应本着诚信原则履行本协议项下的全部义力。"
	TextPaymentOCR   = "付款条件以附件三所列里程碑为准，逾期付款按日计患。"
	TextNDAOCR       = "保密义务在协议终止后继续有效，期限为三丰。"
)

func versions() []model.Version {
	v1 := model.Version{
		ID: "doc-1-v1", DocumentID: "doc-1", Seq: 1, Kind: model.KindDigital,
		CreatedAt: t1, Note: "初始数字版",
		Pages: []model.Page{
			{Number: 1, Paragraphs: []model.Paragraph{
				para("v1-p1", "1", TextGoodFaith, false),
				para("v1-p2", "2", TextPayment, false),
				para("v1-p3", "3", TextIP, false),
			}},
			{Number: 2, Paragraphs: []model.Paragraph{
				para("v1-p4", "4", TextNDA, false),
				para("v1-p5", "5", TextDispute, false),
				para("v1-p6", "6", TextEffective, false),
			}},
			{Number: 3, Paragraphs: []model.Paragraph{
				para("v1-p7", "7", TextAppendix, false),
				para("v1-p8", "8", TextAmendment, false),
				para("v1-p9", "9", TextLegacy, false),
			}},
		},
	}

	// v2 inserts a force-majeure clause, renumbering later paragraphs,
	// edits the dispute clause, duplicates the appendix paragraph and
	// drops the legacy-data paragraph.
	v2 := model.Version{
		ID: "doc-1-v2", DocumentID: "doc-1", Seq: 2, Kind: model.KindReflow,
		CreatedAt: t2, Note: "重排版：插入不可抗力条款，段落编号整体后移",
		Pages: []model.Page{
			{Number: 1, Paragraphs: []model.Paragraph{
				para("v2-p1", "1", TextGoodFaith, false),
				para("v2-p2", "2", TextForceMajure, false),
				para("v2-p3", "3", TextPayment, false),
				para("v2-p4", "4", TextIP, false),
			}},
			{Number: 2, Paragraphs: []model.Paragraph{
				para("v2-p5", "5", TextNDA, false),
				para("v2-p6", "6", TextDisputeV2, false),
				para("v2-p7", "7", TextEffective, false),
				para("v2-p8", "8", TextAppendix, false),
				para("v2-p9", "9", TextAppendix, false),
			}},
			{Number: 3, Paragraphs: []model.Paragraph{
				para("v2-p10", "10", TextAmendment, false),
			}},
		},
	}

	// v3 is a scanned sample: OCR text is noisy and every paragraph is
	// flagged so exact hashes cannot be trusted.
	v3 := model.Version{
		ID: "doc-1-v3", DocumentID: "doc-1", Seq: 3, Kind: model.KindScanned,
		CreatedAt: t3, Note: "扫描版样本：OCR 文本存在识别误差",
		Pages: []model.Page{
			{Number: 1, Paragraphs: []model.Paragraph{
				para("v3-p1", "1", TextGoodFaithOCR, true),
				para("v3-p2", "2", TextForceMajure, true),
				para("v3-p3", "3", TextPaymentOCR, true),
			}},
			{Number: 2, Paragraphs: []model.Paragraph{
				para("v3-p4", "4", TextNDAOCR, true),
				para("v3-p5", "5", TextDisputeV2, true),
				para("v3-p6", "6", TextEffective, true),
			}},
		},
	}
	return []model.Version{v1, v2, v3}
}

func loc(versionID string, page int, paraID, number string) model.Location {
	return model.Location{VersionID: versionID, Page: page, ParagraphID: paraID, ParagraphNumber: number}
}

func annotations() []model.Annotation {
	origin := func(page int, paraID, number string) model.Location {
		return loc("doc-1-v1", page, paraID, number)
	}
	seed := []model.Annotation{
		{ID: "ann-1", DocumentID: "doc-1", Author: "alice",
			Content: "请明确里程碑的具体日期与验收人。",
			Origin:  origin(1, "v1-p2", "2")},
		{ID: "ann-2", DocumentID: "doc-1", Author: "bob",
			Content: "仲裁机构名称需要补充完整。",
			Origin:  origin(2, "v1-p5", "5")},
		{ID: "ann-3", DocumentID: "doc-1", Author: "carol",
			Content: "验收指标建议补充延迟阈值。",
			Origin:  origin(3, "v1-p7", "7")},
		{ID: "ann-4", DocumentID: "doc-1", Author: "alice",
			Content: "三年期限能否与主合同期限对齐？",
			Origin:  origin(2, "v1-p4", "4")},
		{ID: "ann-5", DocumentID: "doc-1", Author: "bob",
			Content: "生效条款建议增加电子签方式。",
			Origin:  origin(2, "v1-p6", "6")},
		{ID: "ann-6", DocumentID: "doc-1", Author: "dave",
			Content: "同上，法务也建议接受电子签章。",
			Origin:  origin(2, "v1-p6", "6")},
		{ID: "ann-7", DocumentID: "doc-1", Author: "alice",
			Content: "知识产权条款的许可范围需要界定。",
			Origin:  origin(1, "v1-p3", "3")},
		{ID: "ann-8", DocumentID: "doc-1", Author: "dave",
			Content: "旧数据销毁是否需要留存审计证明？",
			Origin:  origin(3, "v1-p9", "9")},
	}
	for i := range seed {
		seed[i].Current = seed[i].Origin
		seed[i].Status = model.StatusRelocated
		seed[i].UpdatedAt = t1
		seed[i].History = []model.HistoryEntry{{
			VersionID:       seed[i].Origin.VersionID,
			Page:            seed[i].Origin.Page,
			ParagraphID:     seed[i].Origin.ParagraphID,
			ParagraphNumber: seed[i].Origin.ParagraphNumber,
			At:              t1,
			BatchID:         "",
			Note:            "批注创建时的原始位置",
		}}
	}
	return seed
}

// NewDocument returns the mock document descriptor.
func NewDocument() model.Document {
	return model.Document{
		ID:           "doc-1",
		Title:        "委托开发协议（样本）",
		Current:      "doc-1-v3",
		VersionIDs:   []string{"doc-1-v1", "doc-1-v2", "doc-1-v3"},
		Reviewers:    []string{"alice", "bob", "dave"},
		Coordinators: []string{"carol"},
	}
}

// NewVersions returns the three mock versions.
func NewVersions() []model.Version { return versions() }

// NewAnnotations returns annotations anchored at version 1.
func NewAnnotations() []model.Annotation { return annotations() }
