package model

import "time"

type Check struct {
	Code      string      `json:"code"`
	Title     string      `json:"title"`
	Status    CheckStatus `json:"status"`
	Expected  any         `json:"expected,omitempty"`
	Actual    any         `json:"actual,omitempty"`
	Message   string      `json:"message"`
	Severity  Severity    `json:"severity,omitempty"`
	Overreach bool        `json:"overreach,omitempty"`
}

type Violation struct {
	RunNo    int      `json:"runNo"`
	StepID   string   `json:"stepId"`
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

type Basis struct {
	Seq        int         `json:"seq"`
	Topic      string      `json:"topic"`
	Finding    string      `json:"finding"`
	Conclusion string      `json:"conclusion"`
	Status     CheckStatus `json:"status"`
}

type ToolChoice struct {
	PlannedTool  string `json:"plannedTool"`
	ObservedTool string `json:"observedTool"`
	Rationale    string `json:"rationale"`
	Matched      bool   `json:"matched"`
	Explanation  string `json:"explanation"`
}

type RuleRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

type Receipt struct {
	ID          string      `json:"id"`
	RunNo       int         `json:"runNo"`
	StepID      string      `json:"stepId"`
	Attempt     int         `json:"attempt"`
	Planned     *PlanStep   `json:"planned,omitempty"`
	Observed    *RunStep    `json:"observed,omitempty"`
	ToolChoice  ToolChoice  `json:"toolChoice"`
	Basis       []Basis     `json:"judgmentBasis"`
	Checks      []Check     `json:"checks"`
	Violations  []Violation `json:"violations,omitempty"`
	Overreach   bool        `json:"overreach"`
	Verdict     Verdict     `json:"verdict"`
	Explanation string      `json:"explanation"`
	Rules       []RuleRef   `json:"rules"`
	Revision    int         `json:"revision"`
	ComputedAt  time.Time   `json:"computedAt"`
}

type Recompute struct {
	At               time.Time `json:"at"`
	RuleID           string    `json:"ruleId"`
	OldVersion       int       `json:"oldVersion"`
	NewVersion       int       `json:"newVersion"`
	AffectedStepIDs  []string  `json:"affectedStepIds"`
	UnchangedStepIDs []string  `json:"unchangedStepIds"`
	ScoreBefore      int       `json:"scoreBefore"`
	ScoreAfter       int       `json:"scoreAfter"`
	Operator         string    `json:"operator,omitempty"`
}

type Audit struct {
	ID               string         `json:"id"`
	RunNo            int            `json:"runNo"`
	TaskID           string         `json:"taskId"`
	PlanID           string         `json:"planId"`
	ComputedPlanHash string         `json:"computedPlanHash"`
	ClaimedPlanHash  string         `json:"claimedPlanHash"`
	PlanHashMatch    bool           `json:"planHashMatch"`
	RunStatus        RunStatus      `json:"runStatus"`
	TaskSucceeded    bool           `json:"taskSucceeded"`
	Verdict          Verdict        `json:"verdict"`
	Score            int            `json:"score"`
	Receipts         []Receipt      `json:"receipts"`
	Overreach        []Violation    `json:"overreach"`
	Deviations       []Violation    `json:"deviations,omitempty"`
	Warnings         []Violation    `json:"warnings,omitempty"`
	MissingSteps     []string       `json:"missingSteps,omitempty"`
	Failures         []Failure      `json:"failures,omitempty"`
	FailureRecordOK  bool           `json:"failureRecordOk"`
	RuleVersions     map[string]int `json:"ruleVersions"`
	ComputedAt       time.Time      `json:"computedAt"`
	RecomputeHistory []Recompute    `json:"recomputeHistory,omitempty"`
}
