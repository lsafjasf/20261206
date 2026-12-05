package relocate

import (
	"sort"

	"github.com/lsafjasf/20261206/internal/model"
	"github.com/lsafjasf/20261206/internal/textutil"
)

func (e *Engine) relocateOne(ann model.Annotation, toVersion string) model.RelocationItem {
	item := model.RelocationItem{
		AnnotationID: ann.ID,
		From:         ann.Origin,
		OriginalText: ann.Content,
		Status:       model.StatusPending,
	}
	v, ok := e.versions[toVersion]
	if !ok {
		item.ConflictNote = "目标版本不存在"
		return item
	}

	all := flatten(toVersion, v)
	originHash := e.originHash(ann)
	samePage := make([]target, 0)
	otherPage := make([]target, 0)
	for _, t := range all {
		if t.para.TextHash != originHash {
			continue
		}
		if t.page == ann.Origin.Page {
			samePage = append(samePage, t)
		} else {
			otherPage = append(otherPage, t)
		}
	}

	// Priority 1: unique same-page hash hit.
	if len(samePage) == 1 {
		return relocated(item, samePage[0], "同页文本哈希唯一命中")
	}

	// Priority 2: unique cross-page hash hit.
	exact := append(append([]target{}, samePage...), otherPage...)
	if len(exact) == 1 {
		return relocated(item, exact[0], "跨页文本哈希唯一命中")
	}

	// Priority 3a: ambiguous exact hits are explicit candidates.
	for _, t := range exact {
		item.Candidates = append(item.Candidates, candidateOf(t, 1, true,
			"文本哈希命中，但存在多个相同段落"))
	}

	// Priority 3b: fuzzy suggestions, including scanned/OCR noise.
	item.Candidates = append(item.Candidates, e.fuzzyCandidates(ann, all, exact)...)
	sortCandidates(item.Candidates)
	if len(item.Candidates) == 0 {
		item.ConflictNote = "目标版本中找不到可匹配段落，保留原文待确认"
	}
	return item
}

func (e *Engine) originHash(ann model.Annotation) string {
	if para, _, ok := e.lookup(ann.Origin.VersionID, ann.Origin.ParagraphID); ok {
		return para.TextHash
	}
	return ""
}

func (e *Engine) originText(ann model.Annotation) string {
	if para, _, ok := e.lookup(ann.Origin.VersionID, ann.Origin.ParagraphID); ok {
		return para.Text
	}
	return ""
}

func flatten(versionID string, v model.Version) []target {
	out := make([]target, 0)
	for _, p := range v.Pages {
		for _, para := range p.Paragraphs {
			out = append(out, target{versionID: versionID, para: para, page: p.Number})
		}
	}
	return out
}

func relocated(item model.RelocationItem, t target, reason string) model.RelocationItem {
	item.Status = model.StatusRelocated
	item.ConflictNote = reason
	item.To = &model.Location{
		VersionID:       t.versionID,
		Page:            t.page,
		ParagraphID:     t.para.ID,
		ParagraphNumber: t.para.Number,
	}
	return item
}

func candidateOf(t target, sim float64, exact bool, reason string) model.Candidate {
	return model.Candidate{
		VersionID:       t.versionID,
		Page:            t.page,
		ParagraphID:     t.para.ID,
		ParagraphNumber: t.para.Number,
		Text:            t.para.Text,
		TextHash:        t.para.TextHash,
		Similarity:      sim,
		Exact:           exact,
		Reason:          reason,
	}
}

func (e *Engine) fuzzyCandidates(ann model.Annotation, all, exact []target) []model.Candidate {
	originText := e.originText(ann)
	if originText == "" {
		return nil
	}
	exactIDs := map[string]bool{}
	for _, t := range exact {
		exactIDs[t.para.ID] = true
	}
	out := make([]model.Candidate, 0)
	for _, t := range all {
		if exactIDs[t.para.ID] {
			continue
		}
		sim := textutil.Similarity(originText, t.para.Text)
		if sim < FuzzyThreshold {
			continue
		}
		reason := "模糊文本匹配，待人工确认"
		if t.para.Scanned {
			reason = "扫描版 OCR 文本模糊匹配，须核对版本与权限后确认"
		}
		out = append(out, candidateOf(t, sim, false, reason))
	}
	return out
}

func sortCandidates(cs []model.Candidate) {
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].Exact != cs[j].Exact {
			return cs[i].Exact
		}
		return cs[i].Similarity > cs[j].Similarity
	})
}
