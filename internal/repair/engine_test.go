package repair

import (
	"testing"
	"time"

	"citationrepair/internal/mockdata"
)

func fixedClock() time.Time {
	return time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
}

func newTestEngine(t *testing.T, base string) *Engine {
	t.Helper()
	return NewEngine(base, mockdata.Sources(base), fixedClock)
}

func TestDedupeCollapsesSameNormalizedURL(t *testing.T) {
	answers := mockdata.SeedAnswers("http://127.0.0.1:46241")
	var dedupe mockdata.Answer
	for _, a := range answers {
		if a.ID == "answer-dedupe" {
			dedupe = a
		}
	}
	kept, removed, dupIDs := dedupeCitations(dedupe.Citations)
	if len(kept) != 1 || kept[0].ID != "cite-dedupe-1" {
		t.Fatalf("expected one kept citation, got %+v", kept)
	}
	if len(removed) != 1 || removed[0].ID != "cite-dedupe-2" {
		t.Fatalf("expected one removed duplicate, got %+v", removed)
	}
	if got := dupIDs["cite-dedupe-1"]; len(got) != 1 || got[0] != "cite-dedupe-2" {
		t.Fatalf("duplicate id audit mismatch: %+v", got)
	}
}

func TestTitleSimilarityNeverAcceptsDecoy(t *testing.T) {
	if got := titleSimilarity("Go 1.24 发布说明：标准库更新",
		"Go 1.24 发布说明：标准库新特性综述"); got < 0.5 {
		t.Fatalf("decoy title should look similar for recall, got %.2f", got)
	}
	cite := mockdata.Citation{
		Title: "Go 1.24 发布说明：标准库更新", PublishedAt: "2025-02-11T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.go124", ArticleID: "article-go124-release",
		KeyFacts: []string{"Go 1.24.0 发布日期为 2025-02-11。"},
	}
	decoy := mockdata.Source{
		Title: "Go 1.24 发布说明：标准库新特性综述", PublishedAt: "2025-03-18T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.go125-preview", ArticleID: "article-go125-preview",
		KeyFacts: []string{"页面属于 Go 1.25 预览"},
	}
	check := CheckResult{StatusCode: 200, FinalURL: decoy.URL, RedirectChain: []string{decoy.URL}}
	eng := newTestEngine(t, "http://127.0.0.1:46241")
	cand := eng.evaluate(cite, decoy, check, 404)
	if cand.Decision != "title_similarity_only" || cand.Evidence.StrongEvidence {
		t.Fatalf("decoy must not be accepted, decision=%s strong=%v", cand.Decision, cand.Evidence.StrongEvidence)
	}
}

func TestMirrorWithIdentityDateAndFactsIsStrong(t *testing.T) {
	cite := mockdata.Citation{
		Title: "X", PublishedAt: "2026-01-15T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.dedupe", ArticleID: "article-dedupe-2026",
		KeyFacts: []string{"去重样本文章发布于 2026-01-15。", "同一镜像可被多个重复引用指向。"},
	}
	mirror := mockdata.Source{
		Kind: "mirror", Title: "X（镜像）", PublishedAt: "2026-01-15T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.dedupe", ArticleID: "article-dedupe-2026",
		MirrorOf: "article-dedupe-2026",
		KeyFacts: cite.KeyFacts,
	}
	check := CheckResult{StatusCode: 200, FinalURL: mirror.URL, RedirectChain: []string{mirror.URL}}
	eng := newTestEngine(t, "http://127.0.0.1:46241")
	cand := eng.evaluate(cite, mirror, check, 404)
	if cand.Decision != "selected_equivalent" || !cand.Evidence.StrongEvidence {
		t.Fatalf("mirror should be accepted, decision=%s strong=%v", cand.Decision, cand.Evidence.StrongEvidence)
	}
	if cand.Evidence.Score > 1 || cand.Evidence.Score <= 0 {
		t.Fatalf("score out of range: %.4f", cand.Evidence.Score)
	}
}

func TestFlakyCandidateFailsCheck(t *testing.T) {
	cite := mockdata.Citation{
		Title: "故障", PublishedAt: "2026-01-20T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.partial-bad", ArticleID: "article-partial-bad",
		KeyFacts: []string{"故障候选应返回 500。"},
	}
	flaky := mockdata.Source{
		Kind: "candidate", Title: "故障", PublishedAt: "2026-01-20T00:00:00Z",
		DOI: cite.DOI, ArticleID: cite.ArticleID, KeyFacts: cite.KeyFacts,
	}
	check := CheckResult{StatusCode: 500, FinalURL: flaky.URL, RedirectChain: []string{flaky.URL}}
	eng := newTestEngine(t, "http://127.0.0.1:46241")
	cand := eng.evaluate(cite, flaky, check, 404)
	if cand.Decision != "check_failed" || cand.Evidence.StrongEvidence {
		t.Fatalf("500 candidate must fail, decision=%s", cand.Decision)
	}
	if cand.Evidence.Score != 0 {
		t.Fatalf("failed check score must be zero, got %.2f", cand.Evidence.Score)
	}
}

func TestNormalizeURLStripsFragment(t *testing.T) {
	a := normalizeURL("http://127.0.0.1:46241/mirror/x#frag")
	b := normalizeURL("http://127.0.0.1:46241/mirror/x")
	if a != b {
		t.Fatalf("fragment normalization failed: %q != %q", a, b)
	}
}

func TestDecideDeliveryStatus(t *testing.T) {
	cases := []struct {
		name string
		in   []Repair
		want string
	}{
		{"all verified", []Repair{{VerificationStatus: "verified_replacement"}}, statusRepaired},
		{"all unverified", []Repair{{VerificationStatus: "unverified"}}, statusUnverified},
		{"mixed", []Repair{
			{VerificationStatus: "verified_replacement"},
			{VerificationStatus: "unverified"},
		}, statusPartiallyRepaired},
		{"healthy", []Repair{{VerificationStatus: "original_verified"}}, statusOriginalValid},
	}
	for _, tc := range cases {
		if got := decideDeliveryStatus(tc.in); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
}
