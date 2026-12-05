package model

// QuestionStatus 问题在待确认队列中的处理状态。
type QuestionStatus string

const (
	StatusPending  QuestionStatus = "pending"
	StatusAnswered QuestionStatus = "answered"
	StatusSkipped  QuestionStatus = "skipped"
	StatusExpired  QuestionStatus = "expired"
)

// Answer 一次被采纳的回答，History 中保留证据重开前的旧回答。
type Answer struct {
	Value     string `json:"value"`
	Caller    string `json:"caller"`
	SegmentID string `json:"segment_id"`
	ReceiptID string `json:"receipt_id"`
	At        string `json:"created_at"`
	Version   int    `json:"version"`
	Late      bool   `json:"late,omitempty"`
}

// Question 待确认问题；用户暂离期间持续保留，不会被重复创建或重复询问。
type Question struct {
	ID          string         `json:"id"`
	TaskID      string         `json:"task_id"`
	PlanID      string         `json:"plan_id"`
	Key         string         `json:"key"`
	Text        string         `json:"text"`
	Tags        []string       `json:"tags,omitempty"`
	Status      QuestionStatus `json:"status"`
	Answer      *Answer        `json:"answer,omitempty"`
	SkipReason  string         `json:"skip_reason,omitempty"`
	History     []Answer       `json:"history,omitempty"`
	EvidenceIDs []string       `json:"evidence_ids,omitempty"`
	Reopened    int            `json:"reopened"`
	Version     int            `json:"version"`
	Deadline    string         `json:"deadline"`
	CreatedAt   string         `json:"created_at"`
	UpdatedAt   string         `json:"updated_at"`
}

// Plan 任务计划版本；修订后旧计划标记 superseded 但完整留存。
type Plan struct {
	ID           string   `json:"id"`
	TaskID       string   `json:"task_id"`
	Version      int      `json:"version"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	QuestionIDs  []string `json:"question_ids"`
	CreatedAt    string   `json:"created_at"`
	SupersededAt string   `json:"superseded_at,omitempty"`
}

// Task 聚合根，维护当前版本号与问题超时时间。
type Task struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Version        int    `json:"version"`
	ActivePlanID   string `json:"active_plan_id,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// Receipt 受理回执，每个分段（回答/跳过/拒绝）都留下一条。
type Receipt struct {
	ID           string `json:"id"`
	BatchID      string `json:"batch_id"`
	TaskID       string `json:"task_id"`
	Index        int    `json:"index"`
	SegmentID    string `json:"segment_id"`
	QuestionKey  string `json:"question_key"`
	QuestionID   string `json:"question_id,omitempty"`
	Caller       string `json:"caller"`
	Source       string `json:"source,omitempty"`
	Action       string `json:"action"`
	Value        string `json:"value,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Outcome      string `json:"outcome"`
	Status       string `json:"status,omitempty"`
	Late         bool   `json:"late,omitempty"`
	DiffID       string `json:"diff_id,omitempty"`
	RejectReason string `json:"reject_reason,omitempty"`
	At           string `json:"created_at"`
	Version      int    `json:"version"`
}

// Batch 一次分段受理的汇总。
type Batch struct {
	ID         string   `json:"id"`
	TaskID     string   `json:"task_id"`
	Accepted   int      `json:"accepted"`
	Competing  int      `json:"competing"`
	Rejected   int      `json:"rejected"`
	DiffIDs    []string `json:"diff_ids"`
	ReceiptIDs []string `json:"receipt_ids"`
	At         string   `json:"created_at"`
	Version    int      `json:"version"`
}

// DiffEntry 差异中的单条原始说法，保留调用方与回执溯源。
type DiffEntry struct {
	Kind        string `json:"kind"`
	QuestionKey string `json:"question_key"`
	Value       string `json:"value"`
	Caller      string `json:"caller"`
	SegmentID   string `json:"segment_id"`
	ReceiptID   string `json:"receipt_id"`
	At          string `json:"created_at"`
}

// Divergence 含糊/冲突差异及其影响范围与处理状态。
type Divergence struct {
	ID                  string      `json:"id"`
	TaskID              string      `json:"task_id"`
	Kind                string      `json:"kind"`
	Status              string      `json:"status"`
	QuestionKeys        []string    `json:"question_keys"`
	Fields              []string    `json:"fields"`
	Values              []string    `json:"values"`
	SegmentIDs          []string    `json:"segment_ids"`
	Callers             []string    `json:"callers"`
	ReceiptIDs          []string    `json:"receipt_ids"`
	Entries             []DiffEntry `json:"entries"`
	Resolution          string      `json:"resolution,omitempty"`
	ResolvedBy          string      `json:"resolved_by,omitempty"`
	ResolutionReceiptID string      `json:"resolution_receipt_id,omitempty"`
	CreatedAt           string      `json:"created_at"`
	UpdatedAt           string      `json:"updated_at"`
	ResolvedAt          string      `json:"resolved_at,omitempty"`
}

// EvidenceImpact 单条证据对单个问题的影响。
type EvidenceImpact struct {
	QuestionID  string `json:"question_id"`
	QuestionKey string `json:"question_key"`
	Before      string `json:"before"`
	After       string `json:"after"`
	Reopened    bool   `json:"reopened"`
}

// Evidence 新一轮证据及其命中的问题范围。
type Evidence struct {
	ID          string           `json:"id"`
	TaskID      string           `json:"task_id"`
	Key         string           `json:"key"`
	TargetType  string           `json:"target_type"`
	TargetValue string           `json:"target_value"`
	Summary     string           `json:"summary"`
	Matched     []EvidenceImpact `json:"matched"`
	CreatedAt   string           `json:"created_at"`
	Version     int              `json:"version"`
}
