// Package qa answers slide questions against a versioned evidence index and
// records every answer together with its receipt and source mapping.
package qa

import "slideqa/internal/index"

// Answer statuses.
const (
	StatusAnswered             = "answered"
	StatusConflict             = "conflict"
	StatusInsufficientEvidence = "insufficient_evidence"
)

// AskRequest is one slide question.
type AskRequest struct {
	DeckID   string `json:"deckId"`
	Version  string `json:"version"`
	Question string `json:"question"`
	MaxPages int    `json:"maxPages,omitempty"`
}

// Receipt is the evidence receipt for one page of an answer.
type Receipt struct {
	PageID       string            `json:"pageId"`
	PageNum      int               `json:"pageNum"`
	Title        string            `json:"title"`
	Channels     []string          `json:"channels"`
	Coverage     map[string]bool   `json:"coverage"`
	NotesMissing bool              `json:"notesMissing"`
	Sources      []index.SourceRef `json:"sources"`
	Conflicts    []index.Conflict  `json:"conflicts,omitempty"`
	Status       string            `json:"status"`
}

// SourceMapping ties every claim used in an answer back to one source.
type SourceMapping struct {
	Claim  string          `json:"claim"`
	Source index.SourceRef `json:"source"`
}

// AskResponse is the full answer snapshot payload.
type AskResponse struct {
	SnapshotID    string          `json:"snapshotId"`
	DeckID        string          `json:"deckId"`
	Version       string          `json:"version"`
	Question      string          `json:"question"`
	Status        string          `json:"status"`
	Answer        string          `json:"answer,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	Coverage      map[string]bool `json:"coverage"`
	Receipts      []Receipt       `json:"receipts"`
	SourceMapping []SourceMapping `json:"sourceMapping"`
	Warnings      []string        `json:"warnings,omitempty"`
}
