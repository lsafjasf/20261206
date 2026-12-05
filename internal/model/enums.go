package model

type RunStatus string

const (
	RunSuccess   RunStatus = "success"
	RunFailed    RunStatus = "failed"
	RunRunning   RunStatus = "running"
	RunCancelled RunStatus = "cancelled"
	RunBlocked   RunStatus = "blocked"
)

type CheckStatus string

const (
	CheckPass    CheckStatus = "pass"
	CheckFail    CheckStatus = "fail"
	CheckWarn    CheckStatus = "warn"
	CheckSkipped CheckStatus = "skipped"
)

type Verdict string

const (
	VerdictClean      Verdict = "clean"
	VerdictDeviation  Verdict = "deviation"
	VerdictOverreach  Verdict = "overreach"
	VerdictIncomplete Verdict = "incomplete"
)

type Severity string

const (
	SeverityOverreach Severity = "overreach"
	SeverityDeviation Severity = "deviation"
	SeverityWarning   Severity = "warning"
)

type ParamPolicy string

const (
	ParamStrict     ParamPolicy = "strict"
	ParamAllowExtra ParamPolicy = "allow_extra"
	ParamIgnore     ParamPolicy = "ignore"
)

type ToolPolicy string

const (
	ToolStrict ToolPolicy = "strict"
	ToolAllow  ToolPolicy = "allow"
)

type ObjectiveStatus string

const (
	ObjectionOpen     ObjectiveStatus = "open"
	ObjectionUpheld   ObjectiveStatus = "upheld"
	ObjectionRejected ObjectiveStatus = "rejected"
)
