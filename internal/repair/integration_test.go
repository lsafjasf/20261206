package repair

import (
	"net"
	"testing"
	"time"

	"citationrepair/internal/mockdata"
	"citationrepair/internal/mockserver"
)

func TestFullBatchAgainstLiveMock(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	base := "http://" + listener.Addr().String()
	server := mockserver.New(base)
	if err := server.StartOnListener(listener); err != nil {
		t.Fatalf("start mock: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })

	answers := mockdata.SeedAnswers(base)
	engine := NewEngine(base, mockdata.Sources(base), func() time.Time {
		return time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	})
	doc := engine.Process("4-0051", "batch-test", answers)

	if got := len(doc.Deliveries); got != 6 {
		t.Fatalf("want 6 deliveries, got %d", got)
	}
	wantStatus := map[string]string{
		"answer-go124-mirror":    statusRepaired,
		"answer-go124-redirect":  statusRepaired,
		"answer-title-decoy":     statusUnverified,
		"answer-dedupe":          statusRepaired,
		"answer-partial-failure": statusPartiallyRepaired,
		"answer-healthy":         statusOriginalValid,
	}
	for _, dl := range doc.Deliveries {
		if want := wantStatus[dl.AnswerID]; dl.Status != want {
			t.Errorf("%s: got status %s want %s", dl.AnswerID, dl.Status, want)
		}
	}

	summary := doc.Summary
	if summary.ReplacementVerified != 4 || summary.UnverifiedCitations != 2 ||
		summary.CheckFailures != 1 || summary.OriginalDead != 6 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(doc.Failures) != 1 || doc.Failures[0].CitationID != "cite-partial-bad" {
		t.Fatalf("partial failure must be isolated and recorded: %+v", doc.Failures)
	}

	// The successful sibling inside the partial-failure answer must survive.
	for _, dl := range doc.Deliveries {
		if dl.AnswerID == "answer-partial-failure" {
			for _, r := range dl.Repairs {
				if r.Citation.ID == "cite-partial-ok" &&
					r.VerificationStatus != "verified_replacement" {
					t.Fatalf("success item cleared by partial failure: %+v", r)
				}
			}
		}
	}
}
