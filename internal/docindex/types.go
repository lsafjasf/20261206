package docindex

import "time"

// ChapterStatus describes where a chapter stands in the index lifecycle.
type ChapterStatus string

const (
	StatusReady  ChapterStatus = "ready"  // accepted into the index
	StatusHeld   ChapterStatus = "held"   // rejected position, waiting on fix chain
	StatusFailed ChapterStatus = "failed" // parse or chunk failure
)

// Chunk is a text segment of a chapter with stable coordinates.
type Chunk struct {
	ID        string `json:"id"`
	ChapterID string `json:"chapter_id"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Text      string `json:"text"`
}

// Chapter is a single document section tracked by the index.
type Chapter struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	TOCVersion int           `json:"toc_version"` // version of the table of contents it was parsed from
	DependsOn  []string      `json:"depends_on"`  // referenced chapter IDs
	Position   int           `json:"position"`    // accepted position, -1 while held
	Chunks     []Chunk       `json:"chunks"`
	Status     ChapterStatus `json:"status"`
	ProcState  string        `json:"proc_state"` // processing state: parsed/chunked/rechunk_kept_original
	Source     string        `json:"source"`     // where this chapter came from
	UpdatedAt  time.Time     `json:"updated_at"`
}

// Issue records a rejected or held chapter plus the chain that must be fixed.
type Issue struct {
	ChapterID string    `json:"chapter_id"`
	Reason    string    `json:"reason"`
	FixChain  []string  `json:"fix_chain"` // ordered chapters that must land first
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// ImportReport summarizes one import or resume run.
type ImportReport struct {
	Source   string   `json:"source"`
	Accepted []string `json:"accepted"`
	Held     []string `json:"held"`
	Failed   []string `json:"failed"`
	Skipped  []string `json:"skipped"` // already present, left untouched on resume
}
