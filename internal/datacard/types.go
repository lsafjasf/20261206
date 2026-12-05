package datacard

import (
	"errors"
	"time"
)

const ArchiveVersion = 1

type SensitivityLevel string

const (
	SensitivityPublic     SensitivityLevel = "public"
	SensitivityInternal   SensitivityLevel = "internal"
	SensitivityPII        SensitivityLevel = "pii"
	SensitivityFinancial  SensitivityLevel = "financial"
	SensitivityRestricted SensitivityLevel = "restricted"
)

func ValidSensitivity(value string) bool {
	switch SensitivityLevel(value) {
	case SensitivityPublic, SensitivityInternal, SensitivityPII,
		SensitivityFinancial, SensitivityRestricted:
		return true
	default:
		return false
	}
}

type SegmentKey string

const (
	SegmentMeaning    SegmentKey = "meaning"
	SegmentSensitive  SegmentKey = "sensitivity"
	SegmentOwner      SegmentKey = "owner"
	SegmentManualNote SegmentKey = "manual_note"
)

func ValidSegment(segment string) bool {
	switch SegmentKey(segment) {
	case SegmentMeaning, SegmentSensitive, SegmentOwner, SegmentManualNote:
		return true
	default:
		return false
	}
}

type SourceRef struct {
	Type       string    `json:"type"`
	ID         string    `json:"id"`
	URI        string    `json:"uri,omitempty"`
	Version    string    `json:"version,omitempty"`
	Hash       string    `json:"hash,omitempty"`
	Note       string    `json:"note,omitempty"`
	RecordedAt time.Time `json:"recorded_at"`
}

type FieldSchema struct {
	Name        string           `json:"name"`
	Meaning     string           `json:"meaning"`
	DataType    string           `json:"data_type"`
	Unit        string           `json:"unit,omitempty"`
	Sensitivity SensitivityLevel `json:"sensitivity"`
	Owner       string           `json:"owner"`
	Required    bool             `json:"required"`
	Deprecated  bool             `json:"deprecated,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
}

type SchemaVersion struct {
	Dataset       string        `json:"dataset"`
	Version       string        `json:"version"`
	ParentVersion string        `json:"parent_version,omitempty"`
	Status        string        `json:"status,omitempty"`
	PublishedAt   time.Time     `json:"published_at"`
	ChangeSummary string        `json:"change_summary"`
	ChangeSource  SourceRef     `json:"change_source"`
	Fields        []FieldSchema `json:"fields"`
}

type DatasetSeed struct {
	Dataset       string          `json:"dataset"`
	DisplayName   string          `json:"display_name"`
	ActiveVersion string          `json:"active_version"`
	Versions      []SchemaVersion `json:"versions"`
}

type SchemaSeed struct {
	Datasets []DatasetSeed `json:"datasets"`
}

type AnomalyCount struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

type FieldQuality struct {
	Total     int            `json:"total"`
	Missing   int            `json:"missing"`
	Anomalies []AnomalyCount `json:"anomalies"`
}

type MockVersion struct {
	SampleSize int                     `json:"sample_size"`
	Fields     map[string]FieldQuality `json:"fields"`
}

type AnomalyCatalogItem struct {
	Title          string `json:"title"`
	Severity       string `json:"severity"`
	Recommendation string `json:"recommendation"`
}

type MockSeed struct {
	MockID         string                        `json:"mock_id"`
	Source         SourceRef                     `json:"source"`
	ObservedAt     time.Time                     `json:"observed_at"`
	AnomalyCatalog map[string]AnomalyCatalogItem `json:"anomaly_catalog"`
	Versions       map[string]MockVersion        `json:"versions"`
}

type Provenance struct {
	Value      string    `json:"value"`
	Manual     bool      `json:"manual"`
	Source     SourceRef `json:"source"`
	UpdatedBy  string    `json:"updated_by,omitempty"`
	UpdatedAt  time.Time `json:"updated_at,omitempty"`
	RevisionID string    `json:"revision_id,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}

type MissingStats struct {
	Total       int       `json:"total"`
	Present     int       `json:"present"`
	Missing     int       `json:"missing"`
	MissingRate float64   `json:"missing_rate"`
	ComputedAt  time.Time `json:"computed_at"`
	Source      SourceRef `json:"source"`
}

type AnomalyBucket struct {
	Code           string  `json:"code"`
	Title          string  `json:"title"`
	Severity       string  `json:"severity"`
	Recommendation string  `json:"recommendation"`
	Count          int     `json:"count"`
	Rate           float64 `json:"rate"`
	Share          float64 `json:"share"`
}

type QualityIssue struct {
	ID       string    `json:"id"`
	Field    string    `json:"field"`
	Code     string    `json:"code"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
	Count    int       `json:"count,omitempty"`
	Auto     bool      `json:"auto"`
	Source   SourceRef `json:"source"`
}

type FieldCard struct {
	Name                string          `json:"name"`
	DataType            string          `json:"data_type"`
	Unit                string          `json:"unit,omitempty"`
	PreviousUnit        string          `json:"previous_unit,omitempty"`
	UnitChanged         bool            `json:"unit_changed"`
	Required            bool            `json:"required"`
	Deprecated          bool            `json:"deprecated,omitempty"`
	Meaning             Provenance      `json:"meaning"`
	Sensitivity         Provenance      `json:"sensitivity"`
	Owner               Provenance      `json:"owner"`
	ManualNote          *Provenance     `json:"manual_note,omitempty"`
	MissingStats        MissingStats    `json:"missing_stats"`
	AnomalyDistribution []AnomalyBucket `json:"anomaly_distribution"`
	QualityIssues       []QualityIssue  `json:"quality_issues"`
	Sources             []SourceRef     `json:"sources"`
	FieldHash           string          `json:"field_hash"`
}

type QualitySummary struct {
	SampleSize           int            `json:"sample_size"`
	MissingTotal         int            `json:"missing_total"`
	AnomalyTotal         int            `json:"anomaly_total"`
	IssueCountBySeverity map[string]int `json:"issue_count_by_severity"`
}

type DataCard struct {
	CardID              string          `json:"card_id"`
	Dataset             string          `json:"dataset"`
	SchemaVersion       string          `json:"schema_version"`
	ParentVersion       string          `json:"parent_version,omitempty"`
	Generation          int64           `json:"generation"`
	Status              string          `json:"status"`
	Active              bool            `json:"active"`
	RecomputeReason     string          `json:"recompute_reason"`
	SchemaHash          string          `json:"schema_hash"`
	ChangeSummary       string          `json:"change_summary"`
	GeneratedAt         time.Time       `json:"generated_at"`
	Sources             []SourceRef     `json:"sources"`
	Diff                *SchemaDiff     `json:"schema_diff,omitempty"`
	QualitySummary      QualitySummary  `json:"quality_summary"`
	AnomalyDistribution []AnomalyBucket `json:"anomaly_distribution"`
	Fields              []FieldCard     `json:"fields"`
}

type UnitChange struct {
	Field    string `json:"field"`
	FromUnit string `json:"from_unit"`
	ToUnit   string `json:"to_unit"`
	FromType string `json:"from_data_type,omitempty"`
	ToType   string `json:"to_data_type,omitempty"`
}

type FieldChange struct {
	Name    string            `json:"name"`
	Change  string            `json:"change"`
	Details map[string]string `json:"details,omitempty"`
}

type SchemaDiff struct {
	Dataset         string        `json:"dataset"`
	FromVersion     string        `json:"from_version"`
	ToVersion       string        `json:"to_version"`
	GeneratedAt     time.Time     `json:"generated_at"`
	AddedFields     []string      `json:"added_fields"`
	RemovedFields   []string      `json:"removed_fields"`
	ChangedFields   []FieldChange `json:"changed_fields"`
	UnitChanges     []UnitChange  `json:"unit_changes"`
	BreakingChanges []string      `json:"breaking_changes"`
	Sources         []SourceRef   `json:"sources"`
}

type SegmentRevision struct {
	ID            string    `json:"id"`
	Dataset       string    `json:"dataset"`
	SchemaVersion string    `json:"schema_version"`
	Field         string    `json:"field"`
	Segment       string    `json:"segment"`
	Value         string    `json:"value"`
	PreviousValue string    `json:"previous_value"`
	Actor         string    `json:"actor"`
	Reason        string    `json:"reason"`
	Source        SourceRef `json:"source"`
	CreatedAt     time.Time `json:"created_at"`
	Generation    int64     `json:"generation"`
}

type ControlEvent struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Dataset   string         `json:"dataset"`
	Version   string         `json:"version"`
	Actor     string         `json:"actor"`
	Reason    string         `json:"reason"`
	CreatedAt time.Time      `json:"created_at"`
	Details   map[string]any `json:"details,omitempty"`
	Source    SourceRef      `json:"source"`
}

type Archive struct {
	ArchiveVersion  int                    `json:"archive_version"`
	UpdatedAt       time.Time              `json:"updated_at"`
	Datasets        map[string]DatasetSeed `json:"datasets"`
	Cards           map[string]DataCard    `json:"cards"`
	Overrides       map[string]Provenance  `json:"overrides"`
	Revisions       []SegmentRevision      `json:"segment_revisions"`
	Events          []ControlEvent         `json:"control_events"`
	CardGenerations map[string]int64       `json:"card_generations"`
	Counter         uint64                 `json:"counter"`
}

type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

func NewAPIError(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}

var ErrNotFound = errors.New("not found")
