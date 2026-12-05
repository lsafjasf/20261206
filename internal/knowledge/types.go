package knowledge

import (
	"time"
)

const (
	StateActive     = "active"
	StateExpiring   = "expiring"
	StateExpired    = "expired"
	StateRestricted = "restricted"
	StateUnlicensed = "unlicensed"
	StatePending    = "pending"
	StateConflict   = "conflict"
)

const (
	EffectAllow = "allow"
	EffectDeny  = "deny"
)

const (
	WarningExpiring   = "expiring"
	WarningExpired    = "expired"
	WarningRestricted = "restricted"
	WarningUnlicensed = "unlicensed"
	WarningConflict   = "conflict"
	WarningPending    = "pending"
)

// Source is a citable knowledge source. ContentKey groups independently
// licensed mirrors of the same underlying material; it is never used to
// merge or discard a source.
type Source struct {
	ID                   string        `json:"id"`
	Title                string        `json:"title"`
	Publisher            string        `json:"publisher,omitempty"`
	ContentKey           string        `json:"content_key,omitempty"`
	AlternativeMaterials []Alternative `json:"alternative_materials,omitempty"`
}

type Alternative struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	Note  string `json:"note,omitempty"`
}

// License is one use clause. Several clauses may apply to a single source.
// Keeping them as a list, rather than selecting one, makes conflicting terms
// visible and preserves both sides of the conflict.
type License struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	Version   int       `json:"version"`
	Regions   []string  `json:"regions"`
	Purposes  []string  `json:"purposes"`
	Effect    string    `json:"effect"`
	StartsAt  time.Time `json:"starts_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Note      string    `json:"note,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Catalog struct {
	Revision  int       `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
	Sources   []Source  `json:"sources"`
	Licenses  []License `json:"licenses"`
}

// RequestContext is the (source-independent) scope used to evaluate licenses.
// Empty values normalize to "global" and "research".
type RequestContext struct {
	Region  string `json:"region"`
	Purpose string `json:"purpose"`
}

type Warning struct {
	Code            string     `json:"code"`
	Severity        string     `json:"severity"`
	SourceID        string     `json:"source_id"`
	Region          string     `json:"region"`
	Purpose         string     `json:"purpose"`
	Message         string     `json:"message"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	SecondsToExpiry int64      `json:"seconds_to_expiry,omitempty"`
	LicenseIDs      []string   `json:"license_ids,omitempty"`
}

// LicenseConflict keeps every involved source and clause side by side.
type LicenseConflict struct {
	ContentKey string    `json:"content_key,omitempty"`
	SourceIDs  []string  `json:"source_ids"`
	LicenseIDs []string  `json:"license_ids"`
	Reason     string    `json:"reason"`
	Licenses   []License `json:"licenses,omitempty"`
}

type SourceStatus struct {
	Source             Source            `json:"source"`
	Region             string            `json:"region"`
	Purpose            string            `json:"purpose"`
	State              string            `json:"state"`
	Allowed            bool              `json:"allowed"`
	Expiring           bool              `json:"expiring"`
	ExpiresAt          *time.Time        `json:"expires_at,omitempty"`
	SecondsToExpiry    int64             `json:"seconds_to_expiry,omitempty"`
	ApplicableLicenses []License         `json:"applicable_licenses"`
	AllLicenses        []License         `json:"all_licenses"`
	Warnings           []Warning         `json:"warnings"`
	Alternatives       []Alternative     `json:"alternatives"`
	Conflicts          []LicenseConflict `json:"conflicts"`
	AffectedAnswers    []AnswerRef       `json:"affected_answers,omitempty"`
}

type WarningGroup struct {
	SourceID     string        `json:"source_id"`
	SourceTitle  string        `json:"source_title"`
	Region       string        `json:"region"`
	Purpose      string        `json:"purpose"`
	State        string        `json:"state"`
	Warnings     []Warning     `json:"warnings"`
	Alternatives []Alternative `json:"alternatives,omitempty"`
}

type WarningReport struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Region      string         `json:"region"`
	Purpose     string         `json:"purpose"`
	WindowHours float64        `json:"window_hours"`
	Warnings    []Warning      `json:"warnings"`
	Groups      []WarningGroup `json:"groups"`
}

type CitedSource struct {
	SourceID     string        `json:"source_id"`
	Title        string        `json:"title"`
	ContentKey   string        `json:"content_key,omitempty"`
	State        string        `json:"state"`
	LicenseIDs   []string      `json:"license_ids"`
	Licenses     []License     `json:"licenses"`
	Alternatives []Alternative `json:"alternatives,omitempty"`
}

type AnswerRef struct {
	AuditID   string    `json:"audit_id"`
	RequestID string    `json:"request_id"`
	BatchID   string    `json:"batch_id"`
	Question  string    `json:"question"`
	Region    string    `json:"region"`
	Purpose   string    `json:"purpose"`
	CreatedAt time.Time `json:"created_at"`
	SourceIDs []string  `json:"source_ids"`
}

type Answer struct {
	AuditID      string            `json:"audit_id"`
	RequestID    string            `json:"request_id"`
	BatchID      string            `json:"batch_id"`
	Requester    string            `json:"requester,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	Revision     int               `json:"license_revision"`
	Query        string            `json:"query"`
	Region       string            `json:"region"`
	Purpose      string            `json:"purpose"`
	Text         string            `json:"text"`
	Sources      []CitedSource     `json:"sources"`
	Warnings     []Warning         `json:"warnings"`
	Alternatives []Alternative     `json:"alternatives"`
	Conflicts    []LicenseConflict `json:"license_conflicts,omitempty"`
}

type BlockedSource struct {
	SourceID     string        `json:"source_id"`
	Title        string        `json:"title"`
	State        string        `json:"state"`
	Reasons      []string      `json:"reasons"`
	ExpiresAt    *time.Time    `json:"expires_at,omitempty"`
	LicenseIDs   []string      `json:"license_ids"`
	Licenses     []License     `json:"licenses"`
	Alternatives []Alternative `json:"alternatives,omitempty"`
}

type BlockedResponse struct {
	Error          string          `json:"error"`
	Message        string          `json:"message"`
	RequestID      string          `json:"request_id"`
	BatchID        string          `json:"batch_id"`
	Region         string          `json:"region"`
	Purpose        string          `json:"purpose"`
	BlockedSources []BlockedSource `json:"blocked_sources"`
	Warnings       []Warning       `json:"warnings"`
	Alternatives   []Alternative   `json:"alternatives"`
}

type Confirmation struct {
	ID             string    `json:"id"`
	BatchID        string    `json:"batch_id"`
	SourceID       string    `json:"source_id"`
	SourceTitle    string    `json:"source_title"`
	Region         string    `json:"region"`
	Purpose        string    `json:"purpose"`
	State          string    `json:"state"`
	WarningCodes   []string  `json:"warning_codes"`
	LicenseIDs     []string  `json:"license_ids"`
	AcknowledgedBy string    `json:"acknowledged_by"`
	Note           string    `json:"note,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Decision struct {
	RequestID      string    `json:"request_id"`
	AuditID        string    `json:"audit_id,omitempty"`
	Kind           string    `json:"kind"`
	State          string    `json:"state"`
	At             time.Time `json:"at"`
	Query          string    `json:"query"`
	SourceIDs      []string  `json:"source_ids"`
	BlockedSources []string  `json:"blocked_sources,omitempty"`
}

type Batch struct {
	BatchID       string         `json:"batch_id"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	Revision      int            `json:"license_revision"`
	Region        string         `json:"region"`
	Purpose       string         `json:"purpose"`
	Snapshot      []SourceStatus `json:"license_snapshot"`
	Confirmations []Confirmation `json:"confirmations"`
	Decisions     []Decision     `json:"decisions"`
}

type LicenseEvent struct {
	EventID         string           `json:"event_id"`
	Kind            string           `json:"kind"`
	At              time.Time        `json:"at"`
	Actor           string           `json:"actor"`
	Reason          string           `json:"reason,omitempty"`
	SourceIDs       []string         `json:"source_ids"`
	Before          []License        `json:"licenses_before"`
	After           []License        `json:"licenses_after"`
	AffectedAnswers []AnswerRef      `json:"affected_answers"`
	Alternatives    []Alternative    `json:"alternative_materials"`
	Conflict        *LicenseConflict `json:"conflict,omitempty"`
}

type CreateAnswerRequest struct {
	Query     string   `json:"query"`
	SourceIDs []string `json:"source_ids"`
	Region    string   `json:"region"`
	Purpose   string   `json:"purpose"`
	BatchID   string   `json:"batch_id,omitempty"`
	Requester string   `json:"requester,omitempty"`
}

type ConfirmationItem struct {
	SourceID    string `json:"source_id"`
	WarningCode string `json:"warning_code,omitempty"`
	Note        string `json:"note,omitempty"`
}

type ConfirmationRequest struct {
	BatchID        string             `json:"batch_id,omitempty"`
	AcknowledgedBy string             `json:"acknowledged_by"`
	Region         string             `json:"region"`
	Purpose        string             `json:"purpose"`
	Note           string             `json:"note,omitempty"`
	Items          []ConfirmationItem `json:"items"`
}

type UpsertLicenseRequest struct {
	SourceID       string     `json:"source_id"`
	LicenseID      string     `json:"license_id,omitempty"`
	Regions        []string   `json:"regions"`
	Purposes       []string   `json:"purposes"`
	Effect         string     `json:"effect,omitempty"`
	StartsAt       *time.Time `json:"starts_at,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	ExpiresInHours *float64   `json:"expires_in_hours,omitempty"`
	Note           string     `json:"note,omitempty"`
	Actor          string     `json:"actor,omitempty"`
}

type MockSourceRequest struct {
	SourceID string `json:"source_id"`
	Actor    string `json:"actor,omitempty"`
}

type RestrictRequest struct {
	SourceID string   `json:"source_id"`
	Regions  []string `json:"regions,omitempty"`
	Purposes []string `json:"purposes,omitempty"`
	Actor    string   `json:"actor,omitempty"`
}

type ClockRequest struct {
	Advance string `json:"advance"`
	Actor   string `json:"actor,omitempty"`
}

type ResetRequest struct {
	Actor string `json:"actor,omitempty"`
}

type MockState struct {
	Now             time.Time `json:"now"`
	ClockOffsetSecs int64     `json:"clock_offset_seconds"`
	Revision        int       `json:"license_revision"`
	SourceCount     int       `json:"source_count"`
	LicenseCount    int       `json:"license_count"`
	AnswerCount     int       `json:"answer_count"`
	BatchCount      int       `json:"batch_count"`
	EventCount      int       `json:"event_count"`
}

type ConfirmationResult struct {
	Batch         Batch          `json:"batch"`
	Confirmations []Confirmation `json:"confirmations"`
}

type MockMutationResult struct {
	Events   []LicenseEvent   `json:"events"`
	Conflict *LicenseConflict `json:"conflict,omitempty"`
	License  *License         `json:"license,omitempty"`
	Now      time.Time        `json:"now"`
	State    MockState        `json:"state"`
}

type APIError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *APIError) Error() string {
	return e.Code + ": " + e.Message
}
