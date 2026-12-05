package domain

import "time"

type VersionRef struct {
	ID            string `json:"id"`
	Version       string `json:"version"`
	Title         string `json:"title"`
	Region        string `json:"region"`
	EffectiveFrom string `json:"effectiveFrom"`
}

type ScopeView struct {
	PolicyID         string         `json:"policyId"`
	VersionID        string         `json:"versionId"`
	Version          string         `json:"version"`
	Region           string         `json:"region"`
	RegionName       string         `json:"regionName"`
	Title            string         `json:"title"`
	EffectiveFrom    string         `json:"effectiveFrom"`
	EffectiveTo      string         `json:"effectiveTo,omitempty"`
	Date             string         `json:"date"`
	State            string         `json:"state"`
	Applicable       bool           `json:"applicable"`
	Reason           string         `json:"reason"`
	Supersedes       *VersionRef    `json:"supersedes,omitempty"`
	SupersededBy     *VersionRef    `json:"supersededBy,omitempty"`
	ClauseCount      int            `json:"clauseCount"`
	ProcessingCounts map[string]int `json:"processingCounts"`
	ConflictIDs      []string       `json:"conflictIds,omitempty"`
}

type Evidence struct {
	ClauseID         string   `json:"clauseId"`
	ClauseKey        string   `json:"clauseKey"`
	Article          string   `json:"article,omitempty"`
	Title            string   `json:"title"`
	Text             string   `json:"text"`
	Tags             []string `json:"tags,omitempty"`
	ProcessingStatus string   `json:"processingStatus"`
	Metric           *Metric  `json:"metric,omitempty"`
	Score            float64  `json:"score"`
	Source           Source   `json:"source"`
	PolicyID         string   `json:"policyId"`
	PolicyName       string   `json:"policyName"`
	Region           string   `json:"region"`
	RegionName       string   `json:"regionName"`
	VersionID        string   `json:"versionId"`
	Version          string   `json:"version"`
	VersionTitle     string   `json:"versionTitle"`
	EffectiveFrom    string   `json:"effectiveFrom"`
	ScopeState       string   `json:"scopeState"`
}

type Dimension struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Value      string `json:"value"`
	Unit       string `json:"unit,omitempty"`
	Region     string `json:"region"`
	RegionName string `json:"regionName"`
	VersionID  string `json:"versionId"`
	Version    string `json:"version"`
	ClauseID   string `json:"clauseId"`
	Source     Source `json:"source"`
}

type FilterTrace struct {
	Date                       string   `json:"date"`
	Region                     string   `json:"region"`
	VersionCount               int      `json:"versionCount"`
	ExcludedByRegion           int      `json:"excludedByRegion"`
	ExcludedByEffectivePeriod  int      `json:"excludedByEffectivePeriod"`
	ExcludedBySupersession     int      `json:"excludedBySupersession"`
	ExcludedByProcessingStatus int      `json:"excludedByProcessingStatus"`
	ApplicableVersionIDs       []string `json:"applicableVersionIds"`
	ReturnedClauses            int      `json:"returnedClauses"`
}

type RegionPanel struct {
	Region         string      `json:"region"`
	RegionName     string      `json:"regionName"`
	Status         string      `json:"status"`
	Answer         string      `json:"answer"`
	AnswerValidity string      `json:"answerValidity"`
	Scopes         []ScopeView `json:"scopes"`
	Scope          *ScopeView  `json:"scope,omitempty"`
	Evidence       []Evidence  `json:"evidence"`
	Dimensions     []Dimension `json:"dimensions"`
	Warnings       []string    `json:"warnings"`
	FilterTrace    FilterTrace `json:"filterTrace"`
}

type ComparisonDimension struct {
	Key       string      `json:"key"`
	Label     string      `json:"label"`
	Different bool        `json:"different"`
	Values    []Dimension `json:"values"`
	Note      string      `json:"note"`
}

type Comparison struct {
	CrossRegion bool                  `json:"crossRegion"`
	Comparable  bool                  `json:"comparable"`
	Marker      string                `json:"marker"`
	Reason      string                `json:"reason"`
	RegionCodes []string              `json:"regionCodes"`
	Dimensions  []ComparisonDimension `json:"dimensions"`
}

type Recheck struct {
	Validity      string       `json:"validity"`
	CheckedAt     time.Time    `json:"checkedAt"`
	Details       []string     `json:"details"`
	InvalidatedBy []VersionRef `json:"invalidatedBy,omitempty"`
}

type SnapshotMeta struct {
	ID                string    `json:"id"`
	CreatedAt         time.Time `json:"createdAt"`
	Kind              string    `json:"kind"`
	PolicyID          string    `json:"policyId"`
	Regions           []string  `json:"regions"`
	Date              string    `json:"date"`
	Status            string    `json:"status"`
	Validity          string    `json:"validity"`
	MatchedVersionIDs []string  `json:"matchedVersionIds"`
	Recheck           *Recheck  `json:"recheck,omitempty"`
}

type Snapshot struct {
	ID                string        `json:"id"`
	CreatedAt         time.Time     `json:"createdAt"`
	Kind              string        `json:"kind"`
	Request           any           `json:"request"`
	Date              string        `json:"date"`
	PolicyID          string        `json:"policyId"`
	Regions           []string      `json:"regions"`
	Status            string        `json:"status"`
	Answer            string        `json:"answer,omitempty"`
	Evidence          []Evidence    `json:"evidence,omitempty"`
	Panels            []RegionPanel `json:"panels,omitempty"`
	Comparison        *Comparison   `json:"comparison,omitempty"`
	Warnings          []string      `json:"warnings,omitempty"`
	MatchedVersionIDs []string      `json:"matchedVersionIds"`
	Validity          string        `json:"validity"`
	Recheck           *Recheck      `json:"recheck,omitempty"`
}

type ConflictDetail struct {
	Message         string `json:"message"`
	ClauseKey       string `json:"clauseKey,omitempty"`
	LeftEvidenceID  string `json:"leftEvidenceId,omitempty"`
	RightEvidenceID string `json:"rightEvidenceId,omitempty"`
	LeftValue       string `json:"leftValue,omitempty"`
	RightValue      string `json:"rightValue,omitempty"`
}

type Conflict struct {
	ID          string           `json:"id"`
	Type        string           `json:"type"`
	PolicyID    string           `json:"policyId"`
	PolicyName  string           `json:"policyName"`
	Region      string           `json:"region"`
	RegionName  string           `json:"regionName"`
	Title       string           `json:"title"`
	Summary     string           `json:"summary"`
	Status      string           `json:"status"`
	Resolution  string           `json:"resolution,omitempty"`
	ResolvedAt  *time.Time       `json:"resolvedAt,omitempty"`
	DetectedAt  time.Time        `json:"detectedAt"`
	VersionIDs  []string         `json:"versionIds"`
	EvidenceIDs []string         `json:"evidenceIds,omitempty"`
	Sources     []Source         `json:"sources"`
	Details     []ConflictDetail `json:"details"`
}

type Invalidation struct {
	ID           string `json:"id"`
	At           string `json:"at"`
	SnapshotID   string `json:"snapshotId"`
	PolicyID     string `json:"policyId"`
	Region       string `json:"region"`
	OldVersionID string `json:"oldVersionId"`
	NewVersionID string `json:"newVersionId"`
	Reason       string `json:"reason"`
}
