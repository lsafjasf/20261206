package domain

import "time"

// SecurityCategory 是关键安全类别集合，命中这些类别的样本任何情况下都全量执行。
var SecurityCategories = map[string]bool{
	"security":        true,
	"security_authnz": true,
}

// Component 是服务中的一个可变更组件（模块/处理单元）。
type Component struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	DependsOn []string `json:"dependsOn"`
}

// Graph 是组件依赖图，并提供反向影响（受影响）传播。
type Graph struct {
	Components []Component `json:"components"`
}

// Sample 是一条回归样本（测试用例）。
type Sample struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Category  string   `json:"category"`
	Component string   `json:"component"`
	Fields    []string `json:"fields"`
	Security  bool     `json:"security"`
	// StablePaths 是变更前后必须完全一致的 JSON 路径（*. 前缀支持数组）。
	StablePaths []string `json:"stablePaths"`
	// AllowedDriftPaths 是允许发生差异的路径（例如 model_id/prompt_hash/meta）。
	AllowedDriftPaths []string `json:"allowedDriftPaths"`
	ExpectStatus      int      `json:"expectStatus"`
}

// HistoryFailure 记录一次历史失败，近期失败样本会被强制纳入子集。
type HistoryFailure struct {
	SampleID string    `json:"sampleId"`
	At       time.Time `json:"at"`
	Detail   string    `json:"detail"`
}

// ChangeRequest 描述一次提示词或模型变更。
type ChangeRequest struct {
	ChangeID         string    `json:"changeId"`
	Kind             string    `json:"kind"`
	Components       []string  `json:"components"`
	ChangedFields    []string  `json:"changedFields"`
	ExcludeSampleIDs []string  `json:"excludeSampleIds"`
	PromptBefore     string    `json:"promptBefore"`
	PromptAfter      string    `json:"promptAfter"`
	ModelBefore      string    `json:"modelBefore"`
	ModelAfter       string    `json:"modelAfter"`
	RequestedAt      time.Time `json:"requestedAt"`
}

// ReasonCode 标识样本入选或排除的原因。
type ReasonCode string

const (
	ReasonSecurityMandatory ReasonCode = "security_mandatory"
	ReasonChangedField      ReasonCode = "changed_field_match"
	ReasonDependencyGraph   ReasonCode = "dependency_graph_impact"
	ReasonHistoryFailure    ReasonCode = "history_failure_recent"
)

// SelectionReason 记录单条样本的入选原因与可追溯证据。
type SelectionReason struct {
	SampleID        string       `json:"sampleId"`
	Selected        bool         `json:"selected"`
	Reasons         []ReasonCode `json:"reasons,omitempty"`
	MatchedFields   []string     `json:"matchedFields,omitempty"`
	ImpactedVia     []string     `json:"impactedVia,omitempty"`
	HistoryEvidence []string     `json:"historyEvidence,omitempty"`
	Security        bool         `json:"security"`
}

// Exclusion 记录被排除（跳过）的样本；安全样本不允许出现在这里。
type Exclusion struct {
	SampleID  string `json:"sampleId"`
	Reason    string `json:"reason"`
	Requested bool   `json:"requested"`
	Security  bool   `json:"security"`
}

// SelectionResult 是子集选择阶段的完整输出。
type SelectionResult struct {
	ChangeID      string            `json:"changeId"`
	SelectedIDs   []string          `json:"selectedSampleIds"`
	SkippedIDs    []string          `json:"skippedSampleIds"`
	Reasons       []SelectionReason `json:"reasons"`
	Exclusions    []Exclusion       `json:"exclusions"`
	TotalSamples  int               `json:"totalSamples"`
	SelectedCount int               `json:"selectedCount"`
	SkippedCount  int               `json:"skippedCount"`
	SecurityTotal int               `json:"securityTotal"`
	// RejectedSecurityExclusions 是请求跳过但被强制保留的安全样本。
	RejectedSecurityExclusions []string `json:"rejectedSecurityExclusions"`
}
