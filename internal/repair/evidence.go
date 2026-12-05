package repair

import (
	"fmt"
	"strings"

	"citationrepair/internal/mockdata"
)

// evaluate scores one candidate with independent evidence signals.
// Title similarity is used only as a recall signal, never as proof.
func (e *Engine) evaluate(cite mockdata.Citation, src mockdata.Source, check CheckResult, originalStatus int) Candidate {
	titleSim := titleSimilarity(cite.Title, src.Title)
	contentSim := contentSimilarity(cite.Title, src.Title, cite.KeyFacts, src.KeyFacts)
	factMatches := countFactMatches(cite.KeyFacts, src.KeyFacts)

	citeDate, citeOK := parseDate(cite.PublishedAt)
	srcDate, srcOK := parseDate(src.PublishedAt)
	dateMatch := citeOK && srcOK && sameDay(citeDate, srcDate)
	dateDelta := 0
	if citeOK && srcOK && !dateMatch {
		dateDelta = dayDelta(citeDate, srcDate)
	}

	identifierMatch := src.ArticleID != "" && src.ArticleID == cite.ArticleID &&
		src.DOI != "" && src.DOI == cite.DOI
	mirrorIdentity := src.Kind == "mirror" && src.MirrorOf != "" &&
		src.MirrorOf == cite.ArticleID
	redirectValid := src.Kind == "redirect" && len(check.RedirectChain) > 1 &&
		check.StatusCode == 200 && check.FinalURL == src.RedirectsTo

	signals := []string{
		fmt.Sprintf("标题相似度 %.2f；标题只用于召回，不能单独证明等价", titleSim),
		fmt.Sprintf("内容/关键事实相似度 %.2f", contentSim),
	}
	missing := []string{}
	if dateMatch {
		signals = append(signals, "引用与候选发布时间落在同一日期")
	} else {
		missing = append(missing, fmt.Sprintf("发布时间不一致（相差 %d 天）", dateDelta))
	}
	if identifierMatch || mirrorIdentity {
		signals = append(signals, "DOI/ArticleID/镜像等价键一致")
	} else {
		missing = append(missing, "缺少一致的 DOI、ArticleID 或镜像等价键")
	}
	signals = append(signals, fmt.Sprintf("关键事实吻合 %d/%d", factMatches, len(cite.KeyFacts)))
	if mirrorIdentity {
		signals = append(signals, "镜像身份键与原文章标识绑定")
	}
	if redirectValid {
		signals = append(signals, "重定向链可追踪且最终页面可读取")
	}
	if factMatches < 2 {
		missing = append(missing, "关键事实交叉印证不足两条")
	}

	score := evidenceScore(titleSim, contentSim, dateMatch, identifierMatch,
		mirrorIdentity, redirectValid, factMatches, len(cite.KeyFacts))

	cand := Candidate{
		Source:             src,
		Check:              check,
		OriginalStatusCode: originalStatus,
		Evidence: Evidence{
			TitleSimilarity:   titleSim,
			ContentSimilarity: contentSim,
			DateMatch:         dateMatch,
			DateDeltaDays:     dateDelta,
			IdentifierMatch:   identifierMatch,
			KeyFactMatches:    factMatches,
			KeyFactTotal:      len(cite.KeyFacts),
			RedirectValid:     len(check.RedirectChain) > 1,
			MirrorIdentity:    mirrorIdentity,
			Signals:           signals,
			Score:             score,
		},
	}

	// A candidate whose page cannot be read can never be accepted.
	if check.StatusCode != 200 {
		cand.Evidence.IdentifierMatch = false
		cand.Evidence.MirrorIdentity = false
		cand.Evidence.RedirectValid = false
		cand.Evidence.KeyFactMatches = 0
		cand.Evidence.StrongEvidence = false
		cand.Evidence.Score = 0
		cand.Evidence.MissingEvidence = append(missing, "候选 URL 未返回可用页面")
		cand.Decision = "check_failed"
		cand.DecisionReason = "候选来源返回 500，属于部分失败，不能作为已验证替代"
		return cand
	}

	// Strong evidence requires identity plus date plus at least two fact matches.
	strong := (identifierMatch || mirrorIdentity || redirectValid) &&
		dateMatch && factMatches >= 2
	cand.Evidence.StrongEvidence = strong
	if strong {
		cand.Evidence.MissingEvidence = nil
		cand.Decision = "selected_equivalent"
		cand.DecisionReason = "多重独立证据一致：身份标识、发布时间和关键事实相互印证"
		return cand
	}

	cand.Evidence.MissingEvidence = missing
	cand.Decision = "title_similarity_only"
	cand.DecisionReason = "标题高度相似但缺少身份/时间/内容交叉证据，禁止自动替换，标记为未验证"
	return cand
}

// evidenceScore is a transparent weighted blend; the accept/reject decision
// never depends on this score alone, only on the strong-evidence rule.
func evidenceScore(titleSim, contentSim float64, dateMatch, identifierMatch,
	mirrorIdentity, redirectValid bool, factMatches, factTotal int) float64 {
	score := 0.10*titleSim + 0.25*contentSim
	if dateMatch {
		score += 0.15
	}
	if identifierMatch {
		score += 0.15
	}
	if mirrorIdentity || redirectValid {
		score += 0.15
	}
	if factTotal > 0 {
		score += 0.20 * float64(factMatches) / float64(factTotal)
	}
	if score > 1 {
		score = 1
	}
	return round4(score)
}

func (e *Engine) buildReason(cite mockdata.Citation, src mockdata.Source,
	check CheckResult, cand Candidate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "原引用 %s（%s）校验结果为 HTTP %d；候选 %s（kind=%s）通过 DOI/ArticleID/等价键、发布时间 %s、关键事实 %d/%d 和内容相似度 %.2f 交叉验证，标题相似度 %.2f 仅作召回信号；最终回读证据为 %s",
		cite.ID, cite.URL, cand.OriginalStatusCode, src.ID, src.Kind,
		dateOnly(src.PublishedAt), cand.Evidence.KeyFactMatches, cand.Evidence.KeyFactTotal,
		cand.Evidence.ContentSimilarity, cand.Evidence.TitleSimilarity, check.FinalURL)
	if src.Kind == "redirect" && len(check.RedirectChain) > 1 {
		fmt.Fprintf(&b, "；重定向链为 %s", strings.Join(check.RedirectChain, " -> "))
	}
	return b.String()
}

func successLine(cite mockdata.Citation, repair Repair) string {
	return fmt.Sprintf("- %s 原引用 %s 不可用；已用多重证据等价来源替换为 %s。替换理由：%s",
		cite.Label, cite.URL, repair.ReplacementURL, repair.ReplacementReason)
}

func (e *Engine) unverifiedNotes(candidates []Candidate) []string {
	for _, cand := range candidates {
		if cand.Decision == "check_failed" {
			return []string{cand.DecisionReason}
		}
	}
	for _, cand := range candidates {
		if cand.Decision == "title_similarity_only" {
			return []string{cand.DecisionReason}
		}
	}
	return []string{"未找到候选来源，证据不足，标记为未验证"}
}

func dateOnly(rfc3339 string) string {
	if t, ok := parseDate(rfc3339); ok {
		return t.Format("2006-01-02")
	}
	return rfc3339
}
