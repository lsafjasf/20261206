package domain

import "time"

// Stance describes how a claim sentence relates to a source.
type Stance string

const (
	StanceSupport Stance = "support"
	StanceRefute  Stance = "refute"
)

// Source is a versioned publisher entry loaded from local mock data.
type Source struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Published time.Time `json:"published"`
	Region    string    `json:"region"`
	URL       string    `json:"url,omitempty"`
}

// Retraction marks a specific source version as withdrawn.
type Retraction struct {
	ID            string    `json:"id"`
	SourceID      string    `json:"sourceId"`
	SourceVersion string    `json:"sourceVersion"`
	RetractedAt   time.Time `json:"retractedAt"`
	Reason        string    `json:"reason"`
}

// Claim is a fact-check target split into independently judged sentences.
type Claim struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	SentenceIDs []string `json:"sentenceIds"`
}

// Sentence is the smallest unit that owns a recomputed evidence chain.
type Sentence struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Evidence links one source version to one sentence with a stance.
type Evidence struct {
	ID         string    `json:"id"`
	SentenceID string    `json:"sentenceId"`
	SourceID   string    `json:"sourceId"`
	Version    string    `json:"version"`
	Stance     Stance    `json:"stance"`
	Quote      string    `json:"quote"`
	RecordedAt time.Time `json:"recordedAt"`
	Regions    []string  `json:"regions"`
}

// ArchivedConclusion is a previous judgment retained for audit only. It must
// never suppress or overwrite newly discovered evidence.
type ArchivedConclusion struct {
	ID           string    `json:"id"`
	SentenceID   string    `json:"sentenceId"`
	Verdict      string    `json:"verdict"`
	Rationale    string    `json:"rationale"`
	DecidedAt    time.Time `json:"decidedAt"`
	SupersededAt time.Time `json:"supersededAt,omitempty"`
}

// Dataset is the full local mock snapshot.
type Dataset struct {
	Sources             []Source             `json:"sources"`
	Retractions         []Retraction         `json:"retractions"`
	Claims              []Claim              `json:"claims"`
	Sentences           []Sentence           `json:"sentences"`
	Evidence            []Evidence           `json:"evidence"`
	ArchivedConclusions []ArchivedConclusion `json:"archivedConclusions"`
}
