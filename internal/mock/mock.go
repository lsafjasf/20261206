// Package mock simulates rewrite and translation copy generation locally,
// without any external service. Every job retains its processing status so
// difference ranges and provenance stay traceable.
package mock

import (
	"fmt"
	"strings"
	"time"

	"datasentinel/internal/domain"
	"datasentinel/internal/fingerprint"
)

type JobStatus string

const (
	StatusPending   JobStatus = "pending"
	StatusCompleted JobStatus = "completed"
	StatusFailed    JobStatus = "failed"
)

// Job describes one mock generation request and its result.
type Job struct {
	ID           string              `json:"id"`
	Kind         domain.RelationType `json:"kind"`
	ParentID     string              `json:"parent_id"`
	Status       JobStatus           `json:"status"`
	Language     string              `json:"language"`
	Generated    string              `json:"generated,omitempty"`
	Error        string              `json:"error,omitempty"`
	ParentTokens int                 `json:"parent_token_count"`
	NewTokens    int                 `json:"new_token_count,omitempty"`
	CreatedAt    time.Time           `json:"created_at"`
	CompletedAt  *time.Time          `json:"completed_at,omitempty"`
}

// Generator produces rewrite / translation copies deterministically.
type Generator struct {
	clock func() time.Time
	jobs  []Job
	next  int
}

func NewGenerator(clock func() time.Time) *Generator {
	if clock == nil {
		clock = time.Now
	}
	return &Generator{clock: clock}
}

// Rewrite produces a paraphrase by applying deterministic word substitutions
// plus a prefix/suffix, preserving most of the original wording.
func Rewrite(content string) string {
	replacements := map[string]string{
		"quick": "rapid", "brown": "chestnut", "fox": "vixen",
		"jumps": "leaps", "lazy": "sluggish", "dog": "hound",
		"the": "the", "over": "across",
	}
	tokens := strings.Fields(content)
	for i, tok := range tokens {
		head := strings.TrimRight(tok, ".,!?;:'\"")
		punct := tok[len(head):]
		if rep, ok := replacements[strings.ToLower(head)]; ok && rep != head {
			tokens[i] = rep + punct
		}
	}
	return "Notably, " + strings.Join(tokens, " ") + " In summary."
}

// translationTable is an intentionally small, deterministic toy dictionary.
var translationTable = map[string]string{
	"the": "le", "quick": "rapide", "brown": "brun", "fox": "renard",
	"jumps": "saute", "over": "par-dessus", "lazy": "paresseux", "dog": "chien",
	"hello": "bonjour", "world": "monde",
}

// Translate simulates English -> French. Unknown words are marked [fr:word].
func Translate(content string) string {
	tokens := strings.Fields(content)
	for i, tok := range tokens {
		head := strings.TrimRight(tok, ".,!?;:'\"")
		punct := tok[len(head):]
		if rep, ok := translationTable[strings.ToLower(head)]; ok {
			tokens[i] = rep + punct
		} else if head != "" {
			tokens[i] = "[fr:" + head + "]" + punct
		}
	}
	return strings.Join(tokens, " ")
}

// Run records a pending job, executes it, and stores the completed/failed
// result together with token counts for diff-range reporting.
func (g *Generator) Run(kind domain.RelationType, parentID, parentContent, language string) Job {
	g.next++
	job := Job{
		ID:           fmt.Sprintf("mock-%d", g.next),
		Kind:         kind,
		ParentID:     parentID,
		Status:       StatusPending,
		Language:     language,
		ParentTokens: len(fingerprint.Normalize(parentContent)),
		CreatedAt:    g.clock(),
	}

	switch kind {
	case domain.RelationRewrite:
		job.Generated = Rewrite(parentContent)
	case domain.RelationTranslate:
		job.Generated = Translate(parentContent)
	default:
		job.Status = StatusFailed
		job.Error = "unsupported mock kind: " + string(kind)
		g.jobs = append(g.jobs, job)
		return job
	}

	done := g.clock()
	job.Status = StatusCompleted
	job.CompletedAt = &done
	job.NewTokens = len(fingerprint.Normalize(job.Generated))
	g.jobs = append(g.jobs, job)
	return job
}

func (g *Generator) Jobs() []Job {
	out := make([]Job, len(g.jobs))
	copy(out, g.jobs)
	return out
}
