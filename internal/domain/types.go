package domain

import "time"

// Term status values. Only locked terms participate in recall expansion.
const (
	StatusQuarantined = "quarantined"
	StatusPending     = "pending"
	StatusLocked      = "locked"
	StatusRejected    = "rejected"
)

// Approval actions.
const (
	ActionPromote = "promote"
	ActionLock    = "lock"
	ActionReject  = "reject"
)

// Commit triggers recorded in version archives.
const (
	TriggerLock     = "lock"
	TriggerPromote  = "promote"
	TriggerRollback = "rollback"
)

// Candidate is one proposed translation for a term.
type Candidate struct {
	Translation string  `json:"translation"`
	Confidence  float64 `json:"confidence"`
	Source      string  `json:"source"`
}

// Term is a versioned dictionary entry inside one language pair + domain.
type Term struct {
	ID            string      `json:"id"`
	Source        string      `json:"source"`
	Synonyms      []string    `json:"synonyms,omitempty"`
	Abbreviations []string    `json:"abbreviations,omitempty"`
	Candidates    []Candidate `json:"candidates"`
	Preferred     string      `json:"preferred,omitempty"`
	Confidence    float64     `json:"confidence"`
	Status        string      `json:"status"`
	Version       int         `json:"version"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}

// Surfaces returns every lexical surface that can trigger the term.
func (t Term) Surfaces() []string {
	out := make([]string, 0, 1+len(t.Synonyms)+len(t.Abbreviations))
	out = append(out, t.Source)
	out = append(out, t.Synonyms...)
	out = append(out, t.Abbreviations...)
	return out
}

// Conflict describes cross-term contamination inside one mapping.
type Conflict struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Surface  string   `json:"surface,omitempty"`
	TermIDs  []string `json:"termIds"`
	Options  []string `json:"options"`
	Resolved bool     `json:"resolved"`
	Detail   string   `json:"detail"`
}

// RollbackPoint records which archived version a new version was derived from.
type RollbackPoint struct {
	Version     int    `json:"version"`
	ArchiveFile string `json:"archiveFile"`
}

// VersionArchive is the per-version JSON record: conflicts, affected
// paragraphs and the rollback point are all archived together.
type VersionArchive struct {
	LanguagePair       string         `json:"languagePair"`
	Domain             string         `json:"domain"`
	Version            int            `json:"version"`
	CreatedAt          time.Time      `json:"createdAt"`
	Trigger            string         `json:"trigger"`
	Terms              []Term         `json:"terms"`
	Quarantined        []Term         `json:"quarantined,omitempty"`
	Conflicts          []Conflict     `json:"conflicts"`
	AffectedParagraphs []string       `json:"affectedParagraphs"`
	RollbackPoint      *RollbackPoint `json:"rollbackPoint,omitempty"`
	AuditID            string         `json:"auditId"`
}

// MappingState is the current working state for one language pair + domain.
type MappingState struct {
	LanguagePair string     `json:"languagePair"`
	Domain       string     `json:"domain"`
	Version      int        `json:"version"`
	Terms        []Term     `json:"terms"`
	Quarantined  []Term     `json:"quarantined"`
	Conflicts    []Conflict `json:"conflicts,omitempty"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// AuditEntry is an immutable approval/audit record.
type AuditEntry struct {
	ID           string         `json:"id"`
	Time         time.Time      `json:"time"`
	Actor        string         `json:"actor"`
	Action       string         `json:"action"`
	LanguagePair string         `json:"languagePair"`
	Domain       string         `json:"domain"`
	TermID       string         `json:"termId,omitempty"`
	Note         string         `json:"note,omitempty"`
	Detail       map[string]any `json:"detail,omitempty"`
}

// Paragraph is a searchable document fragment.
type Paragraph struct {
	ID           string `json:"id"`
	LanguagePair string `json:"languagePair"`
	Domain       string `json:"domain"`
	Text         string `json:"text"`
}

// HitTag is the version marker attached to a recall hit.
type HitTag struct {
	TermID       string     `json:"termId"`
	Version      int        `json:"version"`
	Surface      string     `json:"surface"`
	Translation  string     `json:"translation"`
	Contaminated bool       `json:"contaminated"`
	RetaggedFrom int        `json:"retaggedFrom,omitempty"`
	RetaggedAt   *time.Time `json:"retaggedAt,omitempty"`
}

// RunRecord stores the last run of a registered query.
type RunRecord struct {
	At       time.Time `json:"at"`
	Version  int       `json:"mappingVersion"`
	Reason   string    `json:"reason"`
	HitCount int       `json:"hitCount"`
	Tags     []HitTag  `json:"tags"`
}

// RegisteredQuery is tracked so mapping changes can re-run only related ones.
type RegisteredQuery struct {
	ID           string     `json:"id"`
	LanguagePair string     `json:"languagePair"`
	Domain       string     `json:"domain"`
	Region       string     `json:"region,omitempty"`
	Text         string     `json:"text"`
	CreatedAt    time.Time  `json:"createdAt"`
	RunCount     int        `json:"runCount"`
	LastRun      *RunRecord `json:"lastRun,omitempty"`
}
