package domain

import "time"

// SessionStatus 描述分步提交会话状态。
type SessionStatus string

const (
	SessionOpen      SessionStatus = "open"
	SessionApplied   SessionStatus = "applied"
	SessionAbandoned SessionStatus = "abandoned"
)

// SubmittedItem 是会话中针对一个仲裁项提交的判断。
type SubmittedItem struct {
	Key              ChainKey         `json:"key"`
	Citation         Citation         `json:"citation"`
	AnnotatorID      string           `json:"annotatorId"`
	Verdict          Verdict          `json:"verdict"`
	Reason           string           `json:"reason"`
	Sources          []string         `json:"sources,omitempty"`
	ProcessingStatus ProcessingStatus `json:"processingStatus,omitempty"`
	SubmittedAt      time.Time        `json:"submittedAt"`
}

// Step 是一次分步提交动作，允许一次提交多项。
type Step struct {
	Index       int             `json:"index"`
	Note        string          `json:"note,omitempty"`
	Items       []SubmittedItem `json:"items"`
	SubmittedAt time.Time       `json:"submittedAt"`
}

// Session 汇总同一次标注任务的多步提交。
type Session struct {
	ID          string        `json:"id"`
	AnnotatorID string        `json:"annotatorId"`
	Status      SessionStatus `json:"status"`
	Steps       []Step        `json:"steps"`
	CreatedAt   time.Time     `json:"createdAt"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

// FieldDiff 是同一字段在多次判断之间的差异。
type FieldDiff struct {
	Field    string        `json:"field"`
	Values   []interface{} `json:"values"`
	Conflict bool          `json:"conflict"`
}

// ItemComparison 是单个仲裁项的逐项对照结果。
type ItemComparison struct {
	Key              ChainKey         `json:"key"`
	State            ItemState        `json:"state"`
	ProcessingStatus ProcessingStatus `json:"processingStatus"`
	JudgmentCount    int              `json:"judgmentCount"`
	Verdicts         []Verdict        `json:"verdicts"`
	Diffs            []FieldDiff      `json:"diffs"`
	Quarantined      int              `json:"quarantined"`
}

// SessionComparison 是一次会话与现有仲裁链的整体对照。
type SessionComparison struct {
	SessionID string           `json:"sessionId"`
	Items     []ItemComparison `json:"items"`
	Conflicts []ChainKey       `json:"conflicts"`
}
