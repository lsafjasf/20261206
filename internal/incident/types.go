package incident

import "time"

// Symptom 是标准化症状条目，Code 用于机器匹配，Description 供人工阅读。
type Symptom struct {
	Code        string `json:"code"`
	Description string `json:"description,omitempty"`
}

// RootCause 描述历史案例的根因。Confirmed 表示该根因在当年事故中已被确认，
// 但历史确认不等于新事件确认，匹配结果中永远不会自动复用为新事件根因。
type RootCause struct {
	Summary   string   `json:"summary"`
	Confirmed bool     `json:"confirmed"`
	Evidence  []string `json:"evidence,omitempty"`
}

// LeaseRef 是案例发生时相关资源的租约快照。
type LeaseRef struct {
	ResourceID string     `json:"resource_id"`
	Type       string     `json:"type"`
	Status     string     `json:"status"`
	LeasedAt   time.Time  `json:"leased_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
}

// FailureRecord 是资源侧的失败记录（例如租约获取失败、探活失败）。
type FailureRecord struct {
	ID         string    `json:"id"`
	ResourceID string    `json:"resource_id"`
	Kind       string    `json:"kind"`
	Message    string    `json:"message"`
	OccurredAt time.Time `json:"occurred_at"`
}

// SourceSnapshot 记录案例信息的来源快照，保证检索结论可回溯。
type SourceSnapshot struct {
	URI         string    `json:"uri"`
	Hash        string    `json:"hash"`
	ContentType string    `json:"content_type,omitempty"`
	RetrievedAt time.Time `json:"retrieved_at"`
	Excerpt     string    `json:"excerpt,omitempty"`
}

// IncidentCase 是一条历史事故知识。
type IncidentCase struct {
	ID                 string          `json:"id"`
	Title              string          `json:"title"`
	Service            string          `json:"service"`
	ServiceVersion     string          `json:"service_version"`
	Interface          string          `json:"interface"`
	OccurredAt         time.Time       `json:"occurred_at"`
	Symptoms           []Symptom       `json:"symptoms"`
	RootCause          RootCause       `json:"root_cause"`
	InvestigationSteps []string        `json:"investigation_steps,omitempty"`
	Lease              *LeaseRef       `json:"lease,omitempty"`
	Failures           []FailureRecord `json:"failures,omitempty"`
	Source             SourceSnapshot  `json:"source"`
	Tags               []string        `json:"tags,omitempty"`
	Deprecated         bool            `json:"deprecated,omitempty"`
	Notes              string          `json:"notes,omitempty"`
}

// SymptomCodes 提取案例的症状码集合，保持出现顺序。
func (c *IncidentCase) SymptomCodes() []string {
	codes := make([]string, 0, len(c.Symptoms))
	for _, s := range c.Symptoms {
		codes = append(codes, s.Code)
	}
	return codes
}
