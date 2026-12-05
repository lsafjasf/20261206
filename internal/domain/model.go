package domain

import (
	"errors"
	"fmt"
	"time"
)

const DateLayout = "2006-01-02"
const TimestampLayout = time.RFC3339

const (
	StatusVerified        = "verified"
	StatusPendingReview   = "pending_review"
	StatusRetracted       = "retracted"
	StatusConflicted      = "conflicted"
	StatusRejected        = "rejected"
	StatusQuarantined     = "quarantined"
	RecordStatusActive    = "active"
	RecordStatusWithdrawn = "withdrawn"
)

const (
	ScopeCurrent    = "current"
	ScopeExpired    = "expired"
	ScopeUpcoming   = "upcoming"
	ScopeSuperseded = "superseded"
)

const (
	SnapshotRetrieve    = "retrieve"
	SnapshotCompare     = "compare"
	SnapshotAnswered    = "answered"
	SnapshotFailed      = "failed"
	ValidityValid       = "valid"
	ValidityInvalidated = "invalidated"
)

const (
	ConflictOverlap       = "overlapping_versions"
	ConflictValueMismatch = "clause_value_mismatch"
	ConflictOpen          = "open"
	ConflictResolved      = "resolved"
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func NewValidationError(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

type NotFoundError struct {
	Resource string
	ID       string
}

func (e *NotFoundError) Error() string {
	if e.ID == "" {
		return e.Resource + " not found"
	}
	return fmt.Sprintf("%s %q not found", e.Resource, e.ID)
}

func NewNotFoundError(resource, id string) error {
	return &NotFoundError{Resource: resource, ID: id}
}

func IsNotFound(err error) bool {
	var target *NotFoundError
	return errors.As(err, &target)
}

func ParseDate(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, NewValidationError("日期不能为空，格式应为 YYYY-MM-DD")
	}
	parsed, err := time.ParseInLocation(DateLayout, value, time.UTC)
	if err != nil {
		return time.Time{}, NewValidationError("日期 %q 无效，需要 YYYY-MM-DD: %v", value, err)
	}
	return parsed, nil
}

func FormatDate(value time.Time) string { return value.Format(DateLayout) }

func ParseTimestamp(value string) (time.Time, error) {
	return time.Parse(time.RFC3339, value)
}

type Region struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type Source struct {
	Name        string `json:"name"`
	Issuer      string `json:"issuer,omitempty"`
	DocNo       string `json:"docNo,omitempty"`
	Article     string `json:"article,omitempty"`
	URL         string `json:"url,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	RetrievedAt string `json:"retrievedAt,omitempty"`
	Note        string `json:"note,omitempty"`
}

type Metric struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

type Clause struct {
	ID               string   `json:"id"`
	Key              string   `json:"key"`
	Article          string   `json:"article,omitempty"`
	Title            string   `json:"title"`
	Text             string   `json:"text"`
	Tags             []string `json:"tags,omitempty"`
	ProcessingStatus string   `json:"processingStatus"`
	Metric           *Metric  `json:"metric,omitempty"`
	Source           Source   `json:"source"`
}

type Version struct {
	ID               string   `json:"id"`
	PolicyID         string   `json:"policyId"`
	Version          string   `json:"version"`
	Region           string   `json:"region"`
	RegionName       string   `json:"regionName,omitempty"`
	Title            string   `json:"title"`
	EffectiveFrom    string   `json:"effectiveFrom"`
	EffectiveTo      string   `json:"effectiveTo,omitempty"`
	RecordStatus     string   `json:"recordStatus,omitempty"`
	Supersedes       string   `json:"supersedes,omitempty"`
	SupersededBy     string   `json:"supersededBy,omitempty"`
	ProcessingStatus string   `json:"processingStatus,omitempty"`
	Source           Source   `json:"source"`
	Clauses          []Clause `json:"clauses"`
}

type Policy struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Category     string    `json:"category,omitempty"`
	Jurisdiction string    `json:"jurisdiction,omitempty"`
	Description  string    `json:"description,omitempty"`
	Regions      []Region  `json:"regions"`
	Versions     []Version `json:"versions"`
}

func (p *Policy) FindVersion(id string) (*Version, bool) {
	for i := range p.Versions {
		if p.Versions[i].ID == id {
			return &p.Versions[i], true
		}
	}
	return nil, false
}

func (p *Policy) RegionName(code string) string {
	for _, region := range p.Regions {
		if region.Code == code {
			return region.Name
		}
	}
	for _, version := range p.Versions {
		if version.Region == code && version.RegionName != "" {
			return version.RegionName
		}
	}
	return code
}
