// Package model defines the domain types shared by the annotation
// relocation service: versioned PDF documents, paragraph anchors,
// annotations made by multiple reviewers, and relocation batches.
package model

import "time"

// DocumentKind describes how the text layer of a version was produced.
type DocumentKind string

const (
	// KindDigital is a normal digital PDF with an extractable text layer.
	KindDigital DocumentKind = "digital"
	// KindReflow is a re-flowed page sample supplied by the local mock.
	KindReflow DocumentKind = "reflow"
	// KindScanned is a scanned/OCR page sample whose text is unreliable.
	KindScanned DocumentKind = "scanned"
)

// Document is a logical PDF that may have several published versions.
type Document struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Current      string   `json:"currentVersion"`
	VersionIDs   []string `json:"versionIds"`
	Reviewers    []string `json:"reviewers"`
	Coordinators []string `json:"coordinators"`
}

// Version is one published revision of a document. Annotations always
// keep the version at which they were originally authored.
type Version struct {
	ID         string       `json:"id"`
	DocumentID string       `json:"documentId"`
	Seq        int          `json:"seq"`
	Kind       DocumentKind `json:"kind"`
	CreatedAt  time.Time    `json:"createdAt"`
	Note       string       `json:"note"`
	Pages      []Page       `json:"pages"`
}

// Page groups the paragraphs rendered on one PDF page.
type Page struct {
	Number     int         `json:"number"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

// Paragraph is a numbered text block. TextHash is the stable identity
// used to re-anchor annotations across versions.
type Paragraph struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Text     string `json:"text"`
	TextHash string `json:"textHash"`
	Scanned  bool   `json:"scanned"`
}

// Location points at a paragraph inside a concrete document version.
type Location struct {
	VersionID       string `json:"versionId"`
	Page            int    `json:"page"`
	ParagraphID     string `json:"paragraphId"`
	ParagraphNumber string `json:"paragraphNumber"`
}

// MatchStatus is the relocation outcome for an annotation.
type MatchStatus string

const (
	// StatusRelocated means a unique target paragraph was found.
	StatusRelocated MatchStatus = "relocated"
	// StatusPending means no unique match; the original text is retained
	// and a human must confirm one of the candidates (or none).
	StatusPending MatchStatus = "pending_confirmation"
)

// Candidate is a potential new target offered for manual confirmation.
type Candidate struct {
	VersionID       string  `json:"versionId"`
	Page            int     `json:"page"`
	ParagraphID     string  `json:"paragraphId"`
	ParagraphNumber string  `json:"paragraphNumber"`
	Text            string  `json:"text"`
	TextHash        string  `json:"textHash"`
	Similarity      float64 `json:"similarity"`
	Exact           bool    `json:"exact"`
	Reason          string  `json:"reason"`
}

// HistoryEntry records where an annotation was located at a point in time.
type HistoryEntry struct {
	VersionID       string    `json:"versionId"`
	Page            int       `json:"page"`
	ParagraphID     string    `json:"paragraphId"`
	ParagraphNumber string    `json:"paragraphNumber"`
	At              time.Time `json:"at"`
	BatchID         string    `json:"batchId"`
	Note            string    `json:"note"`
}

// Annotation is a reviewer comment anchored to one paragraph.
type Annotation struct {
	ID         string         `json:"id"`
	DocumentID string         `json:"documentId"`
	Author     string         `json:"author"`
	Content    string         `json:"content"`
	Origin     Location       `json:"origin"`
	Current    Location       `json:"current"`
	Status     MatchStatus    `json:"status"`
	Candidates []Candidate    `json:"candidates,omitempty"`
	Conflict   bool           `json:"conflict"`
	History    []HistoryEntry `json:"history"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

// RelocationItem is one annotation's result inside a batch.
type RelocationItem struct {
	AnnotationID string      `json:"annotationId"`
	Status       MatchStatus `json:"status"`
	From         Location    `json:"from"`
	To           *Location   `json:"to,omitempty"`
	Candidates   []Candidate `json:"candidates,omitempty"`
	Conflict     bool        `json:"conflict"`
	ConflictNote string      `json:"conflictNote,omitempty"`
	OriginalText string      `json:"originalText"`
}

// Batch records one relocation run, including conflicts, the handler and
// the historical locations produced. It is persisted as one JSON file.
type Batch struct {
	ID           string           `json:"id"`
	DocumentID   string           `json:"documentId"`
	FromVersion  string           `json:"fromVersion"`
	ToVersion    string           `json:"toVersion"`
	Handler      string           `json:"handler"`
	CreatedAt    time.Time        `json:"createdAt"`
	Items        []RelocationItem `json:"items"`
	ConflictIDs  []string         `json:"conflictIds"`
	PendingIDs   []string         `json:"pendingIds"`
	RelocatedIDs []string         `json:"relocatedIds"`
}

// SideBySideRow is one row of the version comparison view.
type SideBySideRow struct {
	AnnotationID string      `json:"annotationId"`
	Author       string      `json:"author"`
	Content      string      `json:"content"`
	Status       MatchStatus `json:"status"`
	Conflict     bool        `json:"conflict"`
	OldVersion   Location    `json:"oldVersion"`
	OldText      string      `json:"oldText"`
	NewVersion   *Location   `json:"newVersion,omitempty"`
	NewText      string      `json:"newText,omitempty"`
	Candidates   []Candidate `json:"candidates,omitempty"`
}

// Confirmation resolves a pending annotation manually.
type Confirmation struct {
	AnnotationID string `json:"annotationId"`
	VersionID    string `json:"versionId"`
	ParagraphID  string `json:"paragraphId"`
	Handler      string `json:"handler"`
}
