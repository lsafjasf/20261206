// Package model defines the domain types for the review-rule service.
package model

import "time"

// Level is a review grade produced by a rule.
type Level string

const (
	LevelLow      Level = "low"
	LevelMedium   Level = "medium"
	LevelHigh     Level = "high"
	LevelCritical Level = "critical"
)

// Rule identifies one versioned review rule. A rule targets a text
// fragment and assigns a Level when its Threshold is met.
type Rule struct {
	ID        string   `json:"id"`
	Version   int      `json:"version"`
	Fragment  string   `json:"fragment"`
	Level     Level    `json:"level"`
	Threshold float64  `json:"threshold"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Status    string   `json:"status"` // active | retired
}

// RuleVersion pins a rule to one of its versions.
type RuleVersion struct {
	RuleID  string `json:"ruleId"`
	Version int    `json:"version"`
}

// ConflictKind classifies why a set of rules cannot be merged.
type ConflictKind string

const (
	ConflictDuplicate     ConflictKind = "duplicate"
	ConflictContradiction ConflictKind = "contradiction"
	ConflictUnobservable  ConflictKind = "unobservable"
)

// Evidence is a single observable fact attached to a conflict.
type Evidence struct {
	Source     string `json:"source"`
	Detail     string `json:"detail"`
	Observable bool   `json:"observable"`
}

// Conflict groups rule versions that overlap on one fragment.
type Conflict struct {
	ID           string        `json:"id"`
	Kind         ConflictKind  `json:"kind"`
	Fragment     string        `json:"fragment"`
	RuleVersions []RuleVersion `json:"ruleVersions"`
	Evidence     []Evidence    `json:"evidence"`
	SampleIDs    []string      `json:"sampleIds"`
	Status       string        `json:"status"` // open | adjudicated
}

// Review is one reviewer's verdict on a sample for one rule version.
// Reference may be empty, which the mock uses to model missing citations.
type Review struct {
	Reviewer    string  `json:"reviewer"`
	RuleID      string  `json:"ruleId"`
	RuleVersion int     `json:"ruleVersion"`
	Level       Level   `json:"level"`
	Score       float64 `json:"score"`
	Reference   string  `json:"reference,omitempty"`
}

// Judgment is the recorded outcome for a sample. Judgments are
// append-only: reruns add new entries instead of rewriting history.
type Judgment struct {
	SampleID    string    `json:"sampleId"`
	RuleID      string    `json:"ruleId"`
	RuleVersion int       `json:"ruleVersion"`
	Level       Level     `json:"level"`
	Score       float64   `json:"score"`
	Outcome     string    `json:"outcome"` // decided | needs-adjudication
	Manual      bool      `json:"manual"`
	DecidedAt   time.Time `json:"decidedAt"`
}

// Sample is a unit of content under review.
type Sample struct {
	ID        string     `json:"id"`
	Content   string     `json:"content"`
	Reviews   []Review   `json:"reviews,omitempty"`
	Judgments []Judgment `json:"judgments,omitempty"`
}

// Adjudication is a human decision resolving a conflict.
type Adjudication struct {
	ConflictID string    `json:"conflictId"`
	FinalLevel Level     `json:"finalLevel"`
	Note       string    `json:"note"`
	DecidedBy  string    `json:"decidedBy"`
	Batch      int       `json:"batch"`
	DecidedAt  time.Time `json:"decidedAt"`
}

// ThresholdRecord archives a rule's previous threshold before an update.
type ThresholdRecord struct {
	RuleID       string    `json:"ruleId"`
	Version      int       `json:"version"`
	OldThreshold float64   `json:"oldThreshold"`
	NewThreshold float64   `json:"newThreshold"`
	Batch        int       `json:"batch"`
	ArchivedAt   time.Time `json:"archivedAt"`
}

// SetBatch records which batch file the adjudication was written to.
func (a *Adjudication) SetBatch(n int) { a.Batch = n }

// SetBatch records which batch file the threshold record was written to.
func (t *ThresholdRecord) SetBatch(n int) { t.Batch = n }

// Lease is a resource lease with a lifecycle status.
type Lease struct {
	ID        string    `json:"id"`
	Resource  string    `json:"resource"`
	Holder    string    `json:"holder"`
	Status    string    `json:"status"` // active | expired | released
	ExpiresAt time.Time `json:"expiresAt"`
}
