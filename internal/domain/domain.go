// Package domain defines the core contract-clause and obligation types.
package domain

import "time"

type ClauseKind string

const (
	KindObligation ClauseKind = "obligation"
	KindException  ClauseKind = "exception"
	KindDefinition ClauseKind = "definition"
)

// Provenance records where a clause came from so that obligation views and
// conflict reports can always present their sources.
type Provenance struct {
	Origin           string `json:"origin"`
	Document         string `json:"document,omitempty"`
	Locator          string `json:"locator,omitempty"`
	ExtractorVersion string `json:"extractorVersion,omitempty"`
}

type Contract struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

// Clause is a versioned contract clause. RefIDs are clauses it quotes/refers
// to; ExceptIDs are clauses for which this clause acts as an exception.
type Clause struct {
	ID         string     `json:"id"`
	ContractID string     `json:"contractId"`
	Version    int        `json:"version"`
	Kind       ClauseKind `json:"kind"`
	Text       string     `json:"text"`
	Priority   int        `json:"priority"`
	RefIDs     []string   `json:"refIds"`
	ExceptIDs  []string   `json:"exceptIds"`
	Source     Provenance `json:"source"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

type Status string

const (
	StatusActive     Status = "active"
	StatusExcepted   Status = "excepted"
	StatusConflicted Status = "conflicted"
	StatusCyclic     Status = "cyclic"
)

// Conflict describes competing clauses that cannot be ordered deterministically.
type Conflict struct {
	TargetID      string       `json:"targetId"`
	Reason        string       `json:"reason"`
	CompetitorIDs []string     `json:"competitorIds"`
	Sources       []Provenance `json:"sources"`
}

// ObligationView is the derived, presented form of an obligation clause.
type ObligationView struct {
	ClauseID               string       `json:"clauseId"`
	ContractID             string       `json:"contractId"`
	Version                int          `json:"version"`
	Text                   string       `json:"text"`
	Priority               int          `json:"priority"`
	Status                 Status       `json:"status"`
	Ambiguous              bool         `json:"ambiguous"`
	AmbiguityReasons       []string     `json:"ambiguityReasons,omitempty"`
	RefIDs                 []string     `json:"refIds"`
	ExceptionIDs           []string     `json:"exceptionIds"`
	OverriddenExceptionIDs []string     `json:"overriddenExceptionIds,omitempty"`
	Sources                []Provenance `json:"sources"`
	Conflicts              []Conflict   `json:"conflicts,omitempty"`
	Interpretation         string       `json:"interpretation,omitempty"`
	RecomputeGeneration    int64        `json:"recomputeGeneration"`
}

type Interpretation struct {
	ClauseID  string    `json:"clauseId"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// SnapshotMeta is a rollback point descriptor; the full state lives beside it.
type SnapshotMeta struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"createdAt"`
	Generation int64     `json:"generation"`
	SHA256     string    `json:"sha256"`
	File       string    `json:"file"`
}
