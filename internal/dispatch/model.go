package dispatch

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

func (r RiskLevel) Rank() int {
	switch r {
	case RiskLow:
		return 1
	case RiskMedium:
		return 2
	case RiskHigh:
		return 3
	case RiskCritical:
		return 4
	default:
		return 0
	}
}

func (r RiskLevel) Valid() bool {
	return r.Rank() > 0
}

type TaskState string

const (
	TaskPending   TaskState = "pending"
	TaskQueued    TaskState = "queued"
	TaskInReview  TaskState = "in_review"
	TaskCompleted TaskState = "completed"
	TaskCanceled  TaskState = "canceled"
)

func (s TaskState) Unfinished() bool {
	return s == TaskPending || s == TaskQueued || s == TaskInReview
}

func (s TaskState) Valid() bool {
	switch s {
	case TaskPending, TaskQueued, TaskInReview, TaskCompleted, TaskCanceled:
		return true
	default:
		return false
	}
}

type ReviewerState string

const (
	ReviewerActive   ReviewerState = "active"
	ReviewerOnLeave  ReviewerState = "on_leave"
	ReviewerInactive ReviewerState = "inactive"
)

func (s ReviewerState) Valid() bool {
	return s == ReviewerActive || s == ReviewerOnLeave || s == ReviewerInactive
}

// Reviewer is the assignment candidate and its durable profile.
type Reviewer struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Specialties []string      `json:"specialties"`
	Capacity    int           `json:"capacity"`
	MaxRisk     RiskLevel     `json:"maxRisk"`
	State       ReviewerState `json:"state"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

type Task struct {
	ID                  string    `json:"id"`
	Title               string    `json:"title"`
	RequiredSpecialties []string  `json:"requiredSpecialties"`
	Risk                RiskLevel `json:"risk"`
	State               TaskState `json:"state"`
	AssigneeID          string    `json:"assigneeId,omitempty"`
	Version             int64     `json:"version"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// WorkloadRecord preserves the local mock provenance and processing metadata.
type WorkloadRecord struct {
	ID               string    `json:"id"`
	ReviewerID       string    `json:"reviewerId"`
	Source           string    `json:"source"`
	ProcessingStatus string    `json:"processingStatus"`
	State            string    `json:"state"`
	Capacity         int       `json:"capacity"`
	ActiveTasks      int       `json:"activeTasks"`
	ObservedAt       time.Time `json:"observedAt"`
}

type QueueOccupancy struct {
	ReviewerID       string        `json:"reviewerId"`
	ReviewerState    ReviewerState `json:"reviewerState"`
	Capacity         int           `json:"capacity"`
	Active           int           `json:"active"`
	Available        int           `json:"available"`
	Utilization      float64       `json:"utilization"`
	UtilizationPct   string        `json:"utilizationPct"`
	Source           string        `json:"source"`
	ProcessingStatus string        `json:"processingStatus"`
	WorkloadState    string        `json:"workloadState"`
	SourceActive     int           `json:"sourceActiveTasks"`
}

type ScoreBreakdown struct {
	Specialty float64 `json:"specialty"`
	Load      float64 `json:"load"`
	Risk      float64 `json:"risk"`
	Total     float64 `json:"total"`
}

type CandidateEvaluation struct {
	ReviewerID       string         `json:"reviewerId"`
	Name             string         `json:"name"`
	Rank             int            `json:"rank"`
	Eligible         bool           `json:"eligible"`
	TaskRisk         RiskLevel      `json:"taskRisk"`
	MaxRisk          RiskLevel      `json:"maxRisk"`
	Specialties      []string       `json:"specialties"`
	SpecialtyMatched []string       `json:"specialtyMatched"`
	SpecialtyMissing []string       `json:"specialtyMissing"`
	Queue            QueueOccupancy `json:"queue"`
	Scores           ScoreBreakdown `json:"scores"`
	Rationale        []string       `json:"rationale"`
	RejectionReasons []string       `json:"rejectionReasons,omitempty"`
	Transferable     bool           `json:"transferable"`
}

type TransferTarget struct {
	ReviewerID string    `json:"reviewerId"`
	Name       string    `json:"name"`
	Score      float64   `json:"score"`
	Available  int       `json:"available"`
	MaxRisk    RiskLevel `json:"maxRisk"`
	Rationale  string    `json:"rationale"`
}

type QueueSummary struct {
	Pending            int `json:"pending"`
	Queued             int `json:"queued"`
	InReview           int `json:"inReview"`
	UnassignedHighRisk int `json:"unassignedHighRisk"`
}

type Decision struct {
	EvaluatedAt           time.Time             `json:"evaluatedAt"`
	Task                  Task                  `json:"task"`
	Queue                 QueueSummary          `json:"queue"`
	Candidates            []CandidateEvaluation `json:"candidates"`
	EligibleCount         int                   `json:"eligibleCount"`
	RecommendedReviewerID string                `json:"recommendedReviewerId,omitempty"`
	AssignmentRationale   []string              `json:"assignmentRationale"`
	TransferTargets       []TransferTarget      `json:"transferTargets"`
}

type AssignmentResult struct {
	RecordID string   `json:"recordId"`
	Decision Decision `json:"decision"`
}

type TaskLock struct {
	Before Task `json:"before"`
	After  Task `json:"after"`
}

type QueueDiff struct {
	ReviewerID  string `json:"reviewerId"`
	ActiveDelta int    `json:"activeDelta"`
	Before      int    `json:"before"`
	After       int    `json:"after"`
}

type LoadSnapshot struct {
	CapturedAt time.Time        `json:"capturedAt"`
	Before     []QueueOccupancy `json:"before"`
	After      []QueueOccupancy `json:"after"`
	Diff       []QueueDiff      `json:"diff"`
}

type AuditRecord struct {
	RecordID        string           `json:"recordId"`
	Kind            string           `json:"kind"`
	OccurredAt      time.Time        `json:"occurredAt"`
	Actor           string           `json:"actor"`
	Reason          string           `json:"reason,omitempty"`
	Outcome         string           `json:"outcome"`
	ReviewerID      string           `json:"reviewerId,omitempty"`
	TaskLocks       []TaskLock       `json:"taskLocks"`
	LoadSnapshot    LoadSnapshot     `json:"loadSnapshot"`
	Rationale       []string         `json:"rationale,omitempty"`
	TransferTargets []TransferTarget `json:"transferTargets,omitempty"`
}

type LeaveImpact struct {
	TaskID     string `json:"taskId"`
	Title      string `json:"title"`
	Outcome    string `json:"outcome"`
	AssigneeID string `json:"assigneeId,omitempty"`
	RecordID   string `json:"recordId,omitempty"`
}

type LeaveResult struct {
	ReviewerID string        `json:"reviewerId"`
	State      ReviewerState `json:"state"`
	Impacted   []LeaveImpact `json:"impacted"`
	Reassigned int           `json:"reassigned"`
	Queued     int           `json:"queued"`
	RecordIDs  []string      `json:"recordIds"`
}

type Seed struct {
	Reviewers []Reviewer       `json:"reviewers"`
	Tasks     []Task           `json:"tasks"`
	Workloads []WorkloadRecord `json:"workloads"`
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func percent(v float64) string {
	return fmt.Sprintf("%.1f%%", v*100)
}

func joined(items []string) string {
	if len(items) == 0 {
		return "无"
	}
	return strings.Join(items, "、")
}
