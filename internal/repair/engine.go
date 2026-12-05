package repair

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"citationrepair/internal/mockdata"
)

// Engine orchestrates checks, evidence evaluation and delivery assembly.
type Engine struct {
	base    string
	checker *Checker
	sources []mockdata.Source
	now     func() time.Time
}

// NewEngine wires the engine with the mock's candidate sources.
func NewEngine(base string, sources []mockdata.Source, now func() time.Time) *Engine {
	return &Engine{
		base:    strings.TrimRight(base, "/"),
		checker: NewChecker(now),
		sources: sources,
		now:     now,
	}
}

// status values
const (
	statusRepaired          = "repaired"
	statusUnverified        = "unverified"
	statusPartiallyRepaired = "partially_repaired"
	statusOriginalValid     = "verified_original"
)

// Process runs the whole batch and returns the delivery document.
func (e *Engine) Process(uid, batchID string, answers []mockdata.Answer) Document {
	doc := Document{
		SchemaVersion: schemaVersion,
		UID:           uid,
		BatchID:       batchID,
		GeneratedAt:   e.now().Format(time.RFC3339Nano),
		MockBaseURL:   e.base,
		Failures:      []Failure{},
	}
	summary := Summary{AnswerTotal: len(answers)}
	allInputCitations := 0
	deadCitations := 0

	for _, answer := range answers {
		allInputCitations += len(answer.Citations)
		delivery := e.processAnswer(answer)
		doc.Deliveries = append(doc.Deliveries, delivery)

		switch delivery.Status {
		case statusRepaired:
			summary.AnswerRepaired++
		case statusPartiallyRepaired:
			summary.AnswerPartiallyRepaired++
		case statusUnverified:
			summary.AnswerUnverified++
		case statusOriginalValid:
			summary.AnswerOriginalValid++
		}
		for _, r := range delivery.Repairs {
			if r.OriginalCheck != nil && r.OriginalCheck.StatusCode != 200 {
				deadCitations++
			}
			switch r.VerificationStatus {
			case "verified_replacement", "verified_redirect":
				summary.ReplacementVerified++
			case "unverified":
				summary.UnverifiedCitations++
				for _, note := range r.Notes {
					if strings.Contains(note, "500") {
						summary.CheckFailures++
					}
				}
			}
		}
	}

	doc.Failures = e.collectFailures(doc.Deliveries)
	if summary.AnswerPartiallyRepaired > 0 {
		summary.PartialFailures = summary.AnswerPartiallyRepaired
	}
	summary.CitationTotal = allInputCitations
	summary.OriginalDead = deadCitations
	doc.Summary = summary
	return doc
}

func (e *Engine) processAnswer(answer mockdata.Answer) Delivery {
	unique, removed, dupIDs := dedupeCitations(answer.Citations)

	repairs := make([]Repair, 0, len(unique))
	reasons := []string{}
	repairedCitations := []map[string]any{}
	annotationLines := []string{}

	for _, cite := range unique {
		repair := e.processCitation(cite, dupIDs[cite.ID])
		repairs = append(repairs, repair)

		annotated := citationToMap(cite)
		annotated["original_url"] = cite.URL
		switch repair.VerificationStatus {
		case "verified_replacement", "verified_redirect":
			annotated["replacement_url"] = repair.ReplacementURL
			annotated["selected_candidate_id"] = repair.SelectedCandidateID
			annotated["verification_status"] = repair.VerificationStatus
			reasons = append(reasons, repair.ReplacementReason)
			annotationLines = append(annotationLines, successLine(cite, repair))
		case "original_verified":
			annotated["verification_status"] = "original_verified"
			annotationLines = append(annotationLines,
				fmt.Sprintf("- %s 原引用 %s 校验通过，保留原链接。", cite.Label, cite.URL))
		default:
			annotated["verification_status"] = "unverified"
			annotationLines = append(annotationLines,
				fmt.Sprintf("- %s 未找到可自动确认的等价证据，保留原引用并标记未验证：%s",
					cite.Label, strings.Join(repair.Notes, "；")))
		}
		repairedCitations = append(repairedCitations, annotated)
	}

	repairedText := answer.Text
	if len(annotationLines) > 0 {
		repairedText = answer.Text + "\n\n证据修复与核验：\n" + strings.Join(annotationLines, "\n")
	}

	status := decideDeliveryStatus(repairs)
	var reasonPtr *[]string
	if len(reasons) > 0 {
		reasonPtr = &reasons
	}

	old := OldAnswer{Text: answer.Text, Citations: unique}
	if len(removed) > 0 {
		old.RemovedDuplicateCitations = removed
	}

	return Delivery{
		AnswerID:  answer.ID,
		Question:  answer.Question,
		Status:    status,
		OldAnswer: old,
		RepairedAnswer: RepairedAnswer{
			Text:      repairedText,
			Citations: repairedCitations,
		},
		ReplacementReasons: reasonPtr,
		Repairs:            repairs,
		Deduplication: Deduplication{
			InputCitations:             len(answer.Citations),
			UniqueCitations:            len(unique),
			RemovedCitations:           removed,
			InputReasons:               len(reasons),
			UniqueReasons:              len(uniqueStrings(reasons)),
			RemovedCandidateDuplicates: 0,
			RemovedDeliveryDuplicates:  0,
		},
		UpdatedAt: e.now().Format(time.RFC3339Nano),
	}
}

func (e *Engine) processCitation(cite mockdata.Citation, duplicateIDs []string) Repair {
	original := e.checker.Check(cite.URL)
	repair := Repair{
		Citation:             cite,
		DuplicateCitationIDs: duplicateIDs,
		OriginalCheck:        &original,
		Candidates:           []Candidate{},
		VerificationStatus:   "unverified",
	}

	if original.StatusCode == 200 {
		repair.VerificationStatus = "original_verified"
		repair.Notes = []string{"原引用可读取且状态可用；不执行替换"}
		return repair
	}

	candidates := e.candidatesFor(cite.ID)
	for _, src := range candidates {
		check := e.checker.Check(src.URL)
		cand := e.evaluate(cite, src, check, original.StatusCode)
		repair.Candidates = append(repair.Candidates, cand)
		if cand.Decision == "selected_equivalent" && repair.SelectedCandidateID == "" {
			repair.SelectedCandidateID = src.ID
			repair.ReplacementURL = check.FinalURL
			if src.Kind == "redirect" {
				repair.VerificationStatus = "verified_redirect"
			} else {
				repair.VerificationStatus = "verified_replacement"
			}
			repair.ReplacementReason = e.buildReason(cite, src, check, cand)
		}
	}

	if repair.VerificationStatus == "unverified" {
		repair.Notes = e.unverifiedNotes(repair.Candidates)
	}
	return repair
}

func (e *Engine) candidatesFor(citationID string) []mockdata.Source {
	out := []mockdata.Source{}
	seen := map[string]struct{}{}
	for _, src := range e.sources {
		if src.CitationID != citationID {
			continue
		}
		if _, ok := seen[src.ID]; ok {
			continue
		}
		seen[src.ID] = struct{}{}
		out = append(out, src)
	}
	return out
}

func decideDeliveryStatus(repairs []Repair) string {
	verified, unverified, original := 0, 0, 0
	for _, r := range repairs {
		switch r.VerificationStatus {
		case "verified_replacement", "verified_redirect":
			verified++
		case "original_verified":
			original++
		default:
			unverified++
		}
	}
	switch {
	case unverified > 0 && verified > 0:
		return statusPartiallyRepaired
	case unverified > 0:
		return statusUnverified
	case verified > 0:
		return statusRepaired
	default:
		return statusOriginalValid
	}
}

func (e *Engine) collectFailures(deliveries []Delivery) []Failure {
	failures := []Failure{}
	for _, d := range deliveries {
		for _, r := range d.Repairs {
			for _, c := range r.Candidates {
				if c.Decision == "check_failed" {
					failures = append(failures, Failure{
						AnswerID:   d.AnswerID,
						CitationID: r.Citation.ID,
						Stage:      "candidate_check",
						Error:      c.Source.ID + " " + c.DecisionReason,
						At:         e.now().Format(time.RFC3339Nano),
					})
				}
			}
		}
	}
	return failures
}

// normalizeURL canonicalizes URLs so duplicate links collapse together.
func normalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

func dedupeCitations(input []mockdata.Citation) ([]mockdata.Citation, []RemovedItem, map[string][]string) {
	kept := []mockdata.Citation{}
	removed := []RemovedItem{}
	dupIDs := map[string][]string{}
	indexByKey := map[string]int{}
	for _, cite := range input {
		key := "url:" + normalizeURL(cite.URL)
		if pos, ok := indexByKey[key]; ok {
			removed = append(removed, RemovedItem{
				ID: cite.ID, Label: cite.Label, URL: cite.URL,
				KeptID: kept[pos].ID, ReasonKey: key,
			})
			dupIDs[kept[pos].ID] = append(dupIDs[kept[pos].ID], cite.ID)
			continue
		}
		indexByKey[key] = len(kept)
		kept = append(kept, cite)
	}
	return kept, removed, dupIDs
}

func uniqueStrings(input []string) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, s := range input {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func citationToMap(cite mockdata.Citation) map[string]any {
	return map[string]any{
		"id":               cite.ID,
		"label":            cite.Label,
		"url":              cite.URL,
		"title":            cite.Title,
		"publisher":        cite.Publisher,
		"published_at":     cite.PublishedAt,
		"doi":              cite.DOI,
		"article_id":       cite.ArticleID,
		"key_facts":        cite.KeyFacts,
		"expected_excerpt": cite.ExpectedExcerpt,
	}
}
