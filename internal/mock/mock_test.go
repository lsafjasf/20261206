package mock

import (
	"strings"
	"testing"
	"time"

	"datasentinel/internal/domain"
)

func TestRewriteJobRetainsStatusAndTokenStats(t *testing.T) {
	gen := NewGenerator(func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) })
	parent := "The quick brown fox jumps over the lazy dog"

	job := gen.Run(domain.RelationRewrite, "p1", parent, "en")
	if job.Status != StatusCompleted {
		t.Fatalf("job status = %s, want completed", job.Status)
	}
	if !strings.Contains(job.Generated, "rapid") || !strings.Contains(job.Generated, "Notably") {
		t.Fatalf("rewrite should apply substitutions and framing, got %q", job.Generated)
	}
	if job.ParentTokens == 0 || job.NewTokens == 0 {
		t.Fatal("token counts must be retained for diff-range reporting")
	}
	if job.CompletedAt == nil {
		t.Fatal("completed job needs a completion timestamp")
	}
}

func TestTranslationJobMarksUnknownWords(t *testing.T) {
	gen := NewGenerator(nil)
	job := gen.Run(domain.RelationTranslate, "p1", "hello world coffee", "fr")
	if job.Status != StatusCompleted {
		t.Fatalf("status = %s", job.Status)
	}
	if !strings.Contains(job.Generated, "bonjour") || !strings.Contains(job.Generated, "[fr:coffee]") {
		t.Fatalf("toy translation failed: %q", job.Generated)
	}
}

func TestUnsupportedKindFails(t *testing.T) {
	gen := NewGenerator(nil)
	job := gen.Run(domain.RelationExact, "p1", "body", "en")
	if job.Status != StatusFailed || job.Error == "" {
		t.Fatalf("unsupported kind must produce a failed job, got %+v", job)
	}
}
