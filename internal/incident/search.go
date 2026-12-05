package incident

import "time"

// SearchRequest 是新事件的检索输入。
// TimeWindowDays<=0 时关闭时间窗约束；AvailableLogs 决定证据门控。
type SearchRequest struct {
	EventID        string    `json:"event_id"`
	Service        string    `json:"service"`
	ServiceVersion string    `json:"service_version"`
	Interface      string    `json:"interface,omitempty"`
	Symptoms       []Symptom `json:"symptoms"`
	OccurredAt     time.Time `json:"occurred_at"`
	TimeWindowDays int       `json:"time_window_days,omitempty"`
	AvailableLogs  []string  `json:"available_logs,omitempty"`
	RequiredLogs   []string  `json:"required_logs,omitempty"`
	ResourceID     string    `json:"resource_id,omitempty"`
}

// ScoreBreakdown 是三维匹配的打分明细，全部归一化到 [0,1]。
type ScoreBreakdown struct {
	Symptom float64 `json:"symptom"`
	Version float64 `json:"version"`
	Time    float64 `json:"time"`
	Total   float64 `json:"total"`
}

// CaseMatch 是单条案例的匹配结果，并列展示相似点与反例依据。
type CaseMatch struct {
	CaseID                string         `json:"case_id"`
	Title                 string         `json:"title"`
	Service               string         `json:"service"`
	ServiceVersion        string         `json:"service_version"`
	Interface             string         `json:"interface"`
	SimilarPoints         []string       `json:"similar_points"`
	CounterPoints         []string       `json:"counter_points"`
	Score                 ScoreBreakdown `json:"score"`
	HistoricalRootCause   RootCause      `json:"historical_root_cause"`
	RootCauseTransferable bool           `json:"root_cause_transferable"`
	LeaseCheck            *LeaseCheck    `json:"lease_check,omitempty"`
	Source                SourceSnapshot `json:"source"`
	MismatchFlagged       bool           `json:"mismatch_flagged"`
}

// LeaseCheck 是对案例资源租约与失败记录的核对结论。
type LeaseCheck struct {
	ResourceID         string   `json:"resource_id"`
	LeaseConsistent    bool     `json:"lease_consistent"`
	FailureRecords     []string `json:"failure_record_ids"`
	ExpiredAtEventTime bool     `json:"expired_at_event_time"`
	Notes              string   `json:"notes,omitempty"`
}

// InterfaceGroup 按服务接口分组展示同一接口下各版本的相似点与反例。
type InterfaceGroup struct {
	Interface string      `json:"interface"`
	Matches   []CaseMatch `json:"matches"`
}

// EvidenceGate 是证据门控结论。根因永远不自动确认。
type EvidenceGate struct {
	MissingLogs        []string `json:"missing_logs"`
	RootCauseConfirmed bool     `json:"root_cause_confirmed"`
	Confidence         string   `json:"confidence"`
	Message            string   `json:"message"`
}

// SearchResult 是检索响应。
type SearchResult struct {
	EventID          string           `json:"event_id"`
	GeneratedAt      time.Time        `json:"generated_at"`
	Groups           []InterfaceGroup `json:"groups"`
	CounterExamples  []CaseMatch      `json:"counter_examples"`
	Evidence         EvidenceGate     `json:"evidence_gate"`
	RecommendedSteps []string         `json:"recommended_steps"`
	ReceiptID        string           `json:"receipt_id"`
}

// MismatchFlag 记录人工对误匹配案例的标记。
type MismatchFlag struct {
	ID        string    `json:"id"`
	ReceiptID string    `json:"receipt_id,omitempty"`
	CaseID    string    `json:"case_id"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// Receipt 是一次检索的完整回执，连同分析备注与来源快照落盘。
type Receipt struct {
	ID            string         `json:"id"`
	Request       SearchRequest  `json:"request"`
	Result        SearchResult   `json:"result"`
	AnalysisNotes string         `json:"analysis_notes"`
	MismatchFlags []MismatchFlag `json:"mismatch_flags,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}
