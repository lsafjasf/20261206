package domain

import "time"

const (
	StatusOpen      = "open"
	StatusReopened  = "reopened"
	StatusConfirmed = "confirmed"
)

type Subject struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	Aliases     []string `json:"aliases,omitempty"`
}

type RecordInput struct {
	RecordID    string            `json:"recordId,omitempty"`
	Source      string            `json:"source"`
	SourceURL   string            `json:"sourceUrl,omitempty"`
	Subject     Subject           `json:"subject"`
	EventType   string            `json:"eventType"`
	Location    string            `json:"location,omitempty"`
	EventTime   *time.Time        `json:"eventTime,omitempty"`
	PublishedAt *time.Time        `json:"publishedAt,omitempty"`
	ObservedAt  *time.Time        `json:"observedAt,omitempty"`
	ClaimText   string            `json:"claimText"`
	Conclusion  string            `json:"conclusion,omitempty"`
	RawText     string            `json:"rawText"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

type Evidence struct {
	RecordID    string            `json:"recordId"`
	Source      string            `json:"source"`
	SourceURL   string            `json:"sourceUrl,omitempty"`
	Subject     Subject           `json:"subject"`
	EventType   string            `json:"eventType"`
	Location    string            `json:"location,omitempty"`
	EventTime   *time.Time        `json:"eventTime,omitempty"`
	PublishedAt *time.Time        `json:"publishedAt,omitempty"`
	ObservedAt  *time.Time        `json:"observedAt,omitempty"`
	ClaimText   string            `json:"claimText"`
	Conclusion  string            `json:"conclusion,omitempty"`
	RawText     string            `json:"rawText"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	ReceivedAt  time.Time         `json:"receivedAt"`
}

type Conflict struct {
	Code       string   `json:"code"`
	Field      string   `json:"field"`
	Message    string   `json:"message"`
	EvidenceID []string `json:"evidenceIds"`
}

type Diagnostic struct {
	At           time.Time `json:"at"`
	Code         string    `json:"code"`
	Message      string    `json:"message"`
	EvidenceID   []string  `json:"evidenceIds,omitempty"`
	RelatedClaim string    `json:"relatedClaimId,omitempty"`
}

type TimelineVersion struct {
	EventTime   *time.Time `json:"eventTime,omitempty"`
	EvidenceIDs []string   `json:"evidenceIds"`
}

type Review struct {
	ReviewID         string     `json:"reviewId"`
	Actor            string     `json:"actor"`
	Conclusion       string     `json:"conclusion"`
	Note             string     `json:"note,omitempty"`
	At               time.Time  `json:"at"`
	SupersededAt     *time.Time `json:"supersededAt,omitempty"`
	SupersededReason string     `json:"supersededReason,omitempty"`
}

type Claim struct {
	ID               string            `json:"id"`
	Signature        string            `json:"signature"`
	SubjectID        string            `json:"subjectId"`
	SubjectName      string            `json:"subjectName"`
	EventType        string            `json:"eventType"`
	Location         string            `json:"location,omitempty"`
	NormalizedClaim  string            `json:"normalizedClaim"`
	Status           string            `json:"status"`
	TimelineVersions []TimelineVersion `json:"timelineVersions"`
	Evidence         []Evidence        `json:"evidence"`
	Conflicts        []Conflict        `json:"conflicts,omitempty"`
	Diagnostics      []Diagnostic      `json:"diagnostics,omitempty"`
	Review           *Review           `json:"review,omitempty"`
	ReviewHistoryIDs []string          `json:"reviewHistoryIds,omitempty"`
	MergedFrom       []string          `json:"mergedFrom,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

type Operation struct {
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	At        time.Time `json:"at"`
	TargetIDs []string  `json:"targetIds,omitempty"`
	Before    any       `json:"before,omitempty"`
	After     any       `json:"after,omitempty"`
}

type StoreData struct {
	Version               int          `json:"version"`
	Records               []Evidence   `json:"records"`
	Claims                []*Claim     `json:"claims"`
	Reviews               []Review     `json:"reviews,omitempty"`
	CrossClaimDiagnostics []Diagnostic `json:"crossClaimDiagnostics,omitempty"`
	Operations            []Operation  `json:"operations"`
	NextID                int          `json:"nextId"`
	LastUpdatedAt         time.Time    `json:"lastUpdatedAt"`
}
